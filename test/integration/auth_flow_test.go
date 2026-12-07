// Package integration holds tests that run the real router against a real
// database, faking only what leaves the process (mail, HIBP).
package integration

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/s09z/go-members-blog/content"
	authhttp "github.com/s09z/go-members-blog/internal/auth/delivery/http"
	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	authpg "github.com/s09z/go-members-blog/internal/auth/repository/postgres"
	authusecase "github.com/s09z/go-members-blog/internal/auth/usecase"
	delivery "github.com/s09z/go-members-blog/internal/delivery/http"
	"github.com/s09z/go-members-blog/internal/delivery/http/httperr"
	"github.com/s09z/go-members-blog/internal/delivery/http/middleware"
	"github.com/s09z/go-members-blog/internal/infrastructure/clock"
	"github.com/s09z/go-members-blog/internal/infrastructure/db"
	"github.com/s09z/go-members-blog/internal/infrastructure/hasher"
	"github.com/s09z/go-members-blog/internal/infrastructure/mail"
	"github.com/s09z/go-members-blog/internal/infrastructure/ratelimit"
	memberhttp "github.com/s09z/go-members-blog/internal/member/delivery/http"
	memberpg "github.com/s09z/go-members-blog/internal/member/repository/postgres"
	posthttp "github.com/s09z/go-members-blog/internal/post/delivery/http"
	postdomain "github.com/s09z/go-members-blog/internal/post/domain"
	"github.com/s09z/go-members-blog/internal/post/repository/embedfs"
	postusecase "github.com/s09z/go-members-blog/internal/post/usecase"
)

const baseURL = "https://blog.test"

// notBreached is the HIBP fake: no password is ever reported as breached.
type notBreached struct{}

func (notBreached) IsBreached(context.Context, string) (bool, error) { return false, nil }

// newRouter wires the router the way cmd/server does, with a real database,
// real repositories, the real auth service and real rate limits; only mail and
// HIBP are fakes.
func newRouter(t *testing.T, mailer *mail.Fake) http.Handler {
	t.Helper()
	return newApp(t, mailer, clock.System{}, hasher.Argon2id{}).router
}

// app is the wired application, with the parts tests look inside.
type app struct {
	router http.Handler
	auth   *authusecase.Service
	pool   *pgxpool.Pool
}

func newApp(t *testing.T, mailer *mail.Fake, clk authusecase.Clock, passwords authusecase.PasswordHasher) app {
	t.Helper()
	return newAppWith(t, mailer, clk, passwords, io.Discard)
}

// wiring is what an extra module of newAppWith is built from.
type wiring struct {
	tx   *db.TxManager
	auth *authusecase.Service
	errs *httperr.Renderer
}

// newAppWith is newApp with the log destination chosen and more modules mounted.
func newAppWith(t *testing.T, mailer *mail.Fake, clk authusecase.Clock, passwords authusecase.PasswordHasher,
	logs io.Writer, extra ...func(wiring) delivery.Module,
) app {
	t.Helper()
	pool := db.NewTestDB(t)
	logger := slog.New(slog.NewTextHandler(logs, nil))

	posts, err := embedfs.New(content.Posts)
	if err != nil {
		t.Fatalf("load posts: %v", err)
	}
	errs := httperr.New(logger,
		httperr.Mapping{Err: postdomain.ErrNotFound, Status: http.StatusNotFound},
		httperr.Mapping{Err: authdomain.ErrTokenInvalid, Status: http.StatusBadRequest},
		httperr.Mapping{Err: authdomain.ErrTokenUsed, Status: http.StatusBadRequest},
		httperr.Mapping{Err: authdomain.ErrTokenExpired, Status: http.StatusBadRequest},
		httperr.Mapping{Err: authdomain.ErrOAuthCallback, Status: http.StatusBadRequest},
		httperr.Mapping{Err: authdomain.ErrOAuthNoVerifiedEmail, Status: http.StatusForbidden},
		httperr.Mapping{Err: authdomain.ErrOAuthEmailUnverified, Status: http.StatusForbidden},
	)
	tx := db.NewTxManager(pool)
	svc, err := authusecase.NewService(
		memberpg.NewMemberRepo(tx), authpg.NewSessionRepo(tx), authpg.NewRefreshRepo(tx), authpg.NewTokenRepo(tx),
		passwords, notBreached{}, mailer, clk, tx, baseURL)
	if err != nil {
		t.Fatalf("build auth service: %v", err)
	}
	authHandler := authhttp.New(authhttp.Deps{
		Service: svc, Errors: errs, Logger: logger,
		Limiter: ratelimit.NewPostgres(tx, clk), Clock: clk,
	})
	accountHandler := memberhttp.New(memberhttp.Deps{
		Service: svc, Errors: errs, Logger: logger, Limiter: ratelimit.NewPostgres(tx, clk),
	})
	modules := []delivery.Module{posthttp.New(postusecase.NewService(posts), errs), authHandler, accountHandler}
	for _, build := range extra {
		modules = append(modules, build(wiring{tx: tx, auth: svc, errs: errs}))
	}
	router := delivery.NewRouter(delivery.RouterDeps{
		Logger: logger, Errors: errs,
		Modules: modules,
		Health:  func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") },
		Session: middleware.Session(svc),
	})
	return app{router: router, auth: svc, pool: pool}
}

func do(h http.Handler, method, path, cookie string, form url.Values) *httptest.ResponseRecorder {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req := httptest.NewRequest(method, path, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: middleware.SessionCookie, Value: cookie})
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// setCookie returns the value the response leaves in the named cookie.
func setCookie(t *testing.T, rec *httptest.ResponseRecorder, name string) string {
	t.Helper()
	// A browser applies Set-Cookie headers in order, so the last one wins.
	var last *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			last = c
		}
	}
	if last == nil || last.MaxAge < 0 || last.Value == "" {
		t.Fatalf("response leaves no %s cookie", name)
	}
	return last.Value
}

// wantCookiesCleared checks that the response leaves the browser without either
// sign-in cookie.
func wantCookiesCleared(t *testing.T, step string, rec *httptest.ResponseRecorder) {
	t.Helper()
	last := map[string]*http.Cookie{}
	for _, c := range rec.Result().Cookies() {
		last[c.Name] = c
	}
	for _, name := range []string{middleware.SessionCookie, middleware.RefreshCookie} {
		if c := last[name]; c == nil || c.MaxAge >= 0 || c.Value != "" {
			t.Fatalf("%s: the %s cookie is not cleared", step, name)
		}
	}
}

// withCookies sends a request carrying exactly these cookies; an empty value
// leaves that cookie out.
func withCookies(h http.Handler, method, path, session, refresh string) *httptest.ResponseRecorder {
	var form url.Values
	if method == http.MethodPost {
		form = url.Values{}
	}
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req := httptest.NewRequest(method, path, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if session != "" {
		req.AddCookie(&http.Cookie{Name: middleware.SessionCookie, Value: session})
	}
	if refresh != "" {
		req.AddCookie(&http.Cookie{Name: middleware.RefreshCookie, Value: refresh})
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

var linkRE = regexp.MustCompile(`https://blog\.test\S+`)

// lastLink returns the path and query of the first link in the newest mail.
func lastLink(t *testing.T, m *mail.Fake, wantTo, wantSubject string) string {
	t.Helper()
	sent := m.Sent()
	if len(sent) == 0 {
		t.Fatal("no mail was sent")
	}
	msg := sent[len(sent)-1]
	if msg.To != wantTo || msg.Subject != wantSubject {
		t.Fatalf("newest mail is to %q subject %q, want %q %q", msg.To, msg.Subject, wantTo, wantSubject)
	}
	link := linkRE.FindString(msg.TextBody)
	if link == "" {
		t.Fatal("mail has no link")
	}
	return strings.TrimPrefix(link, baseURL)
}

func wantStatus(t *testing.T, step string, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("%s: status %d, want %d", step, rec.Code, want)
	}
}

func wantRedirect(t *testing.T, step string, rec *httptest.ResponseRecorder, to string) {
	t.Helper()
	wantStatus(t, step, rec, http.StatusSeeOther)
	if got := rec.Header().Get("Location"); got != to {
		t.Fatalf("%s: redirects to %q, want %q", step, got, to)
	}
}

func TestAuthFlow_SignUpVerifySignInResetSignOut(t *testing.T) {
	mailer := &mail.Fake{}
	h := newRouter(t, mailer)
	const email = "reader@example.com"
	const oldPassword = "correct horse battery staple"
	const newPassword = "another long passphrase 42"

	// Sign up, then take the verification link from the mail.
	wantStatus(t, "sign up", do(h, http.MethodPost, "/signup", "",
		url.Values{"email": {email}, "password": {oldPassword}}), http.StatusOK)
	verifyLink := lastLink(t, mailer, email, "Verify your email")

	// Opening the link, even twice, does not use it up; confirming does, once.
	vu, err := url.Parse(verifyLink)
	if err != nil || vu.Path != "/verify" || vu.Query().Get("token") == "" {
		t.Fatalf("verification link is not a /verify link with a token: %q", verifyLink)
	}
	confirm := url.Values{"token": {vu.Query().Get("token")}}
	wantStatus(t, "verify page", do(h, http.MethodGet, verifyLink, "", nil), http.StatusOK)
	wantStatus(t, "verify page again", do(h, http.MethodGet, verifyLink, "", nil), http.StatusOK)
	wantStatus(t, "confirm email", do(h, http.MethodPost, "/verify", "", confirm), http.StatusOK)
	wantStatus(t, "reused verify link", do(h, http.MethodPost, "/verify", "", confirm), http.StatusBadRequest)

	// Sign in; the account page is now reachable.
	rec := do(h, http.MethodPost, "/signin", "", url.Values{"email": {email}, "password": {oldPassword}})
	wantRedirect(t, "sign in", rec, "/")
	oldSession := setCookie(t, rec, middleware.SessionCookie)
	oldRefresh := setCookie(t, rec, middleware.RefreshCookie)
	acct := do(h, http.MethodGet, "/account", oldSession, nil)
	wantStatus(t, "account while signed in", acct, http.StatusOK)
	if !strings.Contains(acct.Body.String(), email) {
		t.Fatal("account page does not show the member's email")
	}

	// Request a reset and take the link from the mail.
	wantStatus(t, "request reset", do(h, http.MethodPost, "/reset", "",
		url.Values{"email": {email}}), http.StatusOK)
	resetLink := lastLink(t, mailer, email, "Reset your password")
	u, err := url.Parse(resetLink)
	if err != nil || u.Path != "/reset/confirm" || u.Query().Get("token") == "" {
		t.Fatalf("reset link is not a /reset/confirm link with a token: %q", resetLink)
	}
	wantStatus(t, "reset form", do(h, http.MethodGet, resetLink, "", nil), http.StatusOK)

	// Confirm a new password: the old session stops working.
	wantStatus(t, "confirm reset", do(h, http.MethodPost, "/reset/confirm", "",
		url.Values{"token": {u.Query().Get("token")}, "password": {newPassword}}), http.StatusOK)
	if notice := lastLink(t, mailer, email, "Your password was changed"); notice != "/reset" {
		t.Fatalf("password notice links to %q, want /reset", notice)
	}
	wantRedirect(t, "old session after reset", do(h, http.MethodGet, "/account", oldSession, nil), "/signin")
	rec = withCookies(h, http.MethodGet, "/account", "", oldRefresh)
	wantRedirect(t, "old refresh token after reset", rec, "/signin")
	wantCookiesCleared(t, "old refresh token after reset", rec)

	// The reset link is single use.
	wantStatus(t, "reused reset link", do(h, http.MethodPost, "/reset/confirm", "",
		url.Values{"token": {u.Query().Get("token")}, "password": {newPassword}}), http.StatusBadRequest)

	// The old password no longer works; the new one does.
	wantStatus(t, "old password", do(h, http.MethodPost, "/signin", "",
		url.Values{"email": {email}, "password": {oldPassword}}), http.StatusUnauthorized)
	rec = do(h, http.MethodPost, "/signin", "", url.Values{"email": {email}, "password": {newPassword}})
	wantRedirect(t, "sign in with new password", rec, "/")
	newSession := setCookie(t, rec, middleware.SessionCookie)
	newRefresh := setCookie(t, rec, middleware.RefreshCookie)
	wantStatus(t, "account with new session", do(h, http.MethodGet, "/account", newSession, nil), http.StatusOK)

	// Sign out: both cookies are cleared and both tokens are dead server-side.
	rec = withCookies(h, http.MethodPost, "/signout", newSession, newRefresh)
	wantRedirect(t, "sign out", rec, "/signin")
	wantCookiesCleared(t, "sign out", rec)
	wantRedirect(t, "account after sign out", do(h, http.MethodGet, "/account", newSession, nil), "/signin")
	wantRedirect(t, "refresh after sign out", withCookies(h, http.MethodGet, "/account", "", newRefresh), "/signin")
	wantRedirect(t, "account with no cookie", do(h, http.MethodGet, "/account", "", nil), "/signin")
}
