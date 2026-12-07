package authhttp

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	"github.com/s09z/go-members-blog/internal/auth/usecase"
	"github.com/s09z/go-members-blog/internal/delivery/http/httperr"
	"github.com/s09z/go-members-blog/internal/delivery/http/middleware"
)

type fakeService struct {
	signUpErr, signInErr, resetErr, confirmErr, verifyErr error
	signOutErr                                            error
	signInTokens                                          usecase.Tokens
	calls                                                 []string
	signedOut                                             usecase.Tokens
	confirmedPassword                                     string
}

func (f *fakeService) SignUp(_ context.Context, email, _ string) error {
	f.calls = append(f.calls, "signup:"+email)
	return f.signUpErr
}

func (f *fakeService) SignIn(_ context.Context, email, _ string) (usecase.Tokens, error) {
	f.calls = append(f.calls, "signin:"+email)
	return f.signInTokens, f.signInErr
}

func (f *fakeService) SignOut(_ context.Context, session, refresh string) error {
	f.calls = append(f.calls, "signout")
	f.signedOut = usecase.Tokens{Session: session, Refresh: refresh}
	return f.signOutErr
}

func (f *fakeService) VerifyEmail(_ context.Context, raw string) error {
	f.calls = append(f.calls, "verify:"+raw)
	return f.verifyErr
}

func (f *fakeService) RequestReset(_ context.Context, email string) error {
	f.calls = append(f.calls, "reset:"+email)
	return f.resetErr
}

func (f *fakeService) ConfirmReset(_ context.Context, raw, pw string) error {
	f.calls = append(f.calls, "confirm:"+raw)
	f.confirmedPassword = pw
	return f.confirmErr
}

type fakeLimiter struct{ allow bool }

func (l fakeLimiter) Allow(context.Context, string, int, time.Duration) (bool, error) {
	return l.allow, nil
}

type fixedClock struct{ t time.Time }

func (c *fixedClock) Now() time.Time { return c.t }

type env struct {
	svc *fakeService
	mux http.Handler
}

func newEnv(t *testing.T, allow bool) env {
	t.Helper()
	return newEnvWith(t, allow, func(*Deps) {})
}

func newEnvWith(t *testing.T, allow bool, configure func(*Deps)) env {
	t.Helper()
	svc := &fakeService{signInTokens: usecase.Tokens{Session: "raw-session-token", Refresh: "raw-refresh-token"}}
	l := slog.New(slog.NewTextHandler(io.Discard, nil))
	errs := httperr.New(l,
		httperr.Mapping{Err: authdomain.ErrTokenInvalid, Status: http.StatusBadRequest},
		httperr.Mapping{Err: authdomain.ErrTokenUsed, Status: http.StatusBadRequest},
	)
	deps := Deps{
		Service: svc, Errors: errs, Logger: l, Limiter: fakeLimiter{allow: allow},
		Clock: &fixedClock{t: time.Unix(0, 0)},
	}
	configure(&deps)
	h := New(deps)
	h.floor, h.resetFloor = 0, 0
	mux := http.NewServeMux()
	h.Register(mux)
	return env{svc: svc, mux: mux}
}

func (e env) post(path string, v url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(v.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.RemoteAddr = "9.9.9.9:1"
	for _, c := range cookies {
		r.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, r)
	return rec
}

func (e env) get(path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestSignIn_SetsHardenedCookie(t *testing.T) {
	e := newEnv(t, true)
	rec := e.post("/signin", url.Values{"email": {"a@example.com"}, "password": {"correct horse battery"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("got %d -> %q, want 303 -> /", rec.Code, rec.Header().Get("Location"))
	}
	if n := len(rec.Result().Cookies()); n != 2 {
		t.Fatalf("got %d cookies, want session and refresh", n)
	}
	for _, want := range []struct {
		name, value string
		maxAge      int
	}{
		{"__Host-session", "raw-session-token", 15 * 60},
		{"__Host-refresh", "raw-refresh-token", 30 * 24 * 60 * 60},
	} {
		c := cookieNamed(t, rec, want.name)
		if c.Value != want.value || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode ||
			c.Path != "/" || c.Domain != "" || c.MaxAge != want.maxAge {
			t.Fatalf("cookie = %+v, want %+v", c, want)
		}
	}
}

func TestSignIn_SameResponseForUnknownAndWrongPassword(t *testing.T) {
	var codes []int
	var bodies []string
	for _, email := range []string{"unknown@example.com", "unknown@example.com"} {
		e := newEnv(t, true)
		e.svc.signInErr = authdomain.ErrInvalidCredentials // the use case answers both cases this way
		rec := e.post("/signin", url.Values{"email": {email}, "password": {"x"}})
		codes = append(codes, rec.Code)
		bodies = append(bodies, rec.Body.String())
		if len(rec.Result().Cookies()) != 0 {
			t.Fatal("failed sign-in must not set a cookie")
		}
	}
	if codes[0] != http.StatusUnauthorized || codes[0] != codes[1] || bodies[0] != bodies[1] {
		t.Fatalf("responses differ: %v", codes)
	}
	if !strings.Contains(bodies[0], "Invalid email or password") {
		t.Fatal("missing generic message")
	}
}

func TestSignIn_NeverEchoesPassword(t *testing.T) {
	e := newEnv(t, true)
	e.svc.signInErr = authdomain.ErrInvalidCredentials
	rec := e.post("/signin", url.Values{"email": {"a@example.com"}, "password": {"s3cret-value-xyz"}})
	if strings.Contains(rec.Body.String(), "s3cret-value-xyz") {
		t.Fatal("password echoed")
	}
}

func TestSignUp_ResponseSameForDuplicateEmail(t *testing.T) {
	// The use case returns nil for both a new and a duplicate address.
	a, b := newEnv(t, true), newEnv(t, true)
	ra := a.post("/signup", url.Values{"email": {"new@example.com"}, "password": {"a long enough password"}})
	rb := b.post("/signup", url.Values{"email": {"new@example.com"}, "password": {"a long enough password"}})
	if ra.Code != http.StatusOK || ra.Code != rb.Code || ra.Body.String() != rb.Body.String() {
		t.Fatalf("responses differ: %d %d", ra.Code, rb.Code)
	}
	if !strings.Contains(ra.Body.String(), "Check your email") {
		t.Fatal("missing check-your-email page")
	}
}

func TestSignUp_ValidationErrorsShowFieldErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"weak", authdomain.ErrWeakPassword, "at least 12"},
		{"breached", authdomain.ErrBreachedPassword, "data breach"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t, true)
			e.svc.signUpErr = tt.err
			rec := e.post("/signup", url.Values{"email": {"a@example.com"}, "password": {"pw-should-not-echo"}})
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d", rec.Code)
			}
			body := rec.Body.String()
			if !strings.Contains(body, tt.want) || strings.Contains(body, "pw-should-not-echo") {
				t.Fatalf("body = %s", body)
			}
		})
	}
}

func TestSignUp_EmptyFieldsNeverReachService(t *testing.T) {
	e := newEnv(t, true)
	rec := e.post("/signup", url.Values{"email": {""}, "password": {""}})
	if rec.Code != http.StatusUnprocessableEntity || len(e.svc.calls) != 0 {
		t.Fatalf("status %d calls %v", rec.Code, e.svc.calls)
	}
}

func TestSignOut_DeletesSessionAndClearsCookie(t *testing.T) {
	session := &http.Cookie{Name: middleware.SessionCookie, Value: "tok"}
	refresh := &http.Cookie{Name: middleware.RefreshCookie, Value: "ref"}
	tests := []struct {
		name    string
		cookies []*http.Cookie
		want    usecase.Tokens
		calls   int
	}{
		{"both", []*http.Cookie{session, refresh}, usecase.Tokens{Session: "tok", Refresh: "ref"}, 1},
		{"session expired out of the browser", []*http.Cookie{refresh}, usecase.Tokens{Refresh: "ref"}, 1},
		{"session only", []*http.Cookie{session}, usecase.Tokens{Session: "tok"}, 1},
		{"no cookies", nil, usecase.Tokens{}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t, true)
			rec := e.post("/signout", nil, tt.cookies...)
			if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/signin" {
				t.Fatalf("got %d -> %q", rec.Code, rec.Header().Get("Location"))
			}
			if e.svc.signedOut != tt.want || len(e.svc.calls) != tt.calls {
				t.Fatalf("signed out %+v, calls %v", e.svc.signedOut, e.svc.calls)
			}
			if n := len(rec.Result().Cookies()); n != 2 {
				t.Fatalf("got %d cookies, want both cleared", n)
			}
			for _, name := range []string{"__Host-session", "__Host-refresh"} {
				c := cookieNamed(t, rec, name)
				if c.Value != "" || c.MaxAge >= 0 || !c.HttpOnly || !c.Secure ||
					c.SameSite != http.SameSiteLaxMode || c.Path != "/" {
					t.Fatalf("clearing cookie = %+v", c)
				}
			}
		})
	}
}

func TestRateLimited_NoServiceCall(t *testing.T) {
	for _, path := range []string{"/signin", "/signup", "/verify", "/reset", "/reset/confirm"} {
		e := newEnv(t, false)
		rec := e.post(path, url.Values{"email": {"a@example.com"}, "password": {"a long enough password"}, "token": {"t"}})
		if rec.Code != http.StatusTooManyRequests || len(e.svc.calls) != 0 {
			t.Errorf("%s: status %d calls %v", path, rec.Code, e.svc.calls)
		}
	}
}

func TestSignIn_OversizeBodyRejected(t *testing.T) {
	e := newEnv(t, true)
	rec := e.post("/signin", url.Values{"email": {"a@example.com"}, "password": {strings.Repeat("a", 70<<10)}})
	if rec.Code != http.StatusRequestEntityTooLarge || len(e.svc.calls) != 0 {
		t.Fatalf("status %d calls %v", rec.Code, e.svc.calls)
	}
}

// Mail scanners and link previews fetch links, so a GET must not use the token.
func TestVerify_GetShowsConfirmFormWithoutConsuming(t *testing.T) {
	e := newEnv(t, true)
	rec := e.get("/verify?token=abc")
	if rec.Code != http.StatusOK || len(e.svc.calls) != 0 {
		t.Fatalf("status %d calls %v, want 200 and no service call", rec.Code, e.svc.calls)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`method="post" action="/verify"`, `name="token" value="abc"`, "If you did not create this account",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("confirm page lacks %q", want)
		}
	}
}

func TestVerify_PostConsumesToken(t *testing.T) {
	e := newEnv(t, true)
	rec := e.post("/verify", url.Values{"token": {"abc"}})
	if rec.Code != http.StatusOK || len(e.svc.calls) != 1 || e.svc.calls[0] != "verify:abc" {
		t.Fatalf("ok path: %d %v", rec.Code, e.svc.calls)
	}
	if !strings.Contains(rec.Body.String(), "Email verified") {
		t.Fatal("missing success page")
	}
	e.svc.verifyErr = authdomain.ErrTokenInvalid
	if rec := e.post("/verify", url.Values{"token": {"abc"}}); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid token: %d", rec.Code)
	}
}

// The token must come from the form body, never from the URL of a POST.
func TestVerify_PostIgnoresQueryToken(t *testing.T) {
	e := newEnv(t, true)
	e.post("/verify?token=abc", url.Values{})
	if len(e.svc.calls) != 1 || e.svc.calls[0] != "verify:" {
		t.Fatalf("calls = %v, want an empty token", e.svc.calls)
	}
}

func TestResetRequest_SameResponseWhateverHappens(t *testing.T) {
	a, b := newEnv(t, true), newEnv(t, true)
	b.svc.resetErr = errors.New("smtp down") // only known addresses reach the mailer; must not leak
	ra := a.post("/reset", url.Values{"email": {"x@example.com"}})
	rb := b.post("/reset", url.Values{"email": {"x@example.com"}})
	if ra.Code != http.StatusOK || ra.Code != rb.Code || ra.Body.String() != rb.Body.String() {
		t.Fatalf("responses differ: %d %d", ra.Code, rb.Code)
	}
}

func TestResetConfirm(t *testing.T) {
	e := newEnv(t, true)
	if rec := e.get("/reset/confirm?token=abc"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `value="abc"`) {
		t.Fatalf("form: %d", rec.Code)
	}
	if rec := e.post("/reset/confirm", url.Values{"token": {"abc"}, "password": {"a long enough password"}}); rec.Code != http.StatusOK {
		t.Fatalf("success: %d", rec.Code)
	}
	e.svc.confirmErr = authdomain.ErrWeakPassword
	rec := e.post("/reset/confirm", url.Values{"token": {"abc"}, "password": {"short"}})
	if rec.Code != http.StatusUnprocessableEntity || strings.Contains(rec.Body.String(), ">short<") {
		t.Fatalf("weak: %d", rec.Code)
	}
	e.svc.confirmErr = authdomain.ErrTokenInvalid
	if rec := e.post("/reset/confirm", url.Values{"token": {"abc"}, "password": {"a long enough password"}}); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad token: %d", rec.Code)
	}
}

func TestPad_WaitsForFloor(t *testing.T) {
	clk := &fixedClock{t: time.Unix(0, 0)}
	start := clk.Now()
	began := time.Now()
	pad(context.Background(), clk, start, 60*time.Millisecond)
	if d := time.Since(began); d < 55*time.Millisecond {
		t.Fatalf("returned after %v", d)
	}
}

func TestPad_NoWaitWhenFloorElapsed(t *testing.T) {
	clk := &fixedClock{t: time.Unix(10, 0)}
	began := time.Now()
	pad(context.Background(), clk, time.Unix(0, 0), time.Second)
	if time.Since(began) > 100*time.Millisecond {
		t.Fatal("waited although floor elapsed")
	}
}

func TestPad_StopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	began := time.Now()
	pad(ctx, &fixedClock{t: time.Unix(0, 0)}, time.Unix(0, 0), 5*time.Second)
	if time.Since(began) > 100*time.Millisecond {
		t.Fatal("did not stop on cancel")
	}
}

func TestMinResponseTimeIsOneSecond(t *testing.T) {
	if MinResponseTime != time.Second {
		t.Fatal(MinResponseTime)
	}
}
