package authhttp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	"github.com/s09z/go-members-blog/internal/auth/usecase"
	"github.com/s09z/go-members-blog/internal/delivery/http/httperr"
	"github.com/s09z/go-members-blog/internal/delivery/http/middleware"
	"github.com/s09z/go-members-blog/internal/infrastructure/github"
	"github.com/s09z/go-members-blog/internal/infrastructure/oauth"
	member "github.com/s09z/go-members-blog/internal/member/domain"
	githubfake "github.com/s09z/go-members-blog/test/fakes/github"
)

const (
	testState    = "test-state"
	testVerifier = "test-verifier"
	testCode     = "test-code"
	testToken    = "gho_test_access_token"
)

var (
	testMemberID = uuid.MustParse("00000000-0000-0000-0000-000000000001")
	errBoom      = errors.New("boom")
)

// The callback tests sign in an already linked account, so the repositories
// need only the two reads of that path; any other call panics.
type linkedAccounts struct {
	usecase.OAuthAccountRepository
	err error
}

func (a *linkedAccounts) MemberID(context.Context, string, string) (uuid.UUID, error) {
	return testMemberID, a.err
}

type linkedMembers struct{ usecase.MemberRepository }

func (linkedMembers) ByID(_ context.Context, id uuid.UUID) (member.Member, error) {
	return member.Member{ID: id.String()}, nil
}

type directTx struct{}

func (directTx) WithinTx(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }

// fakeSessionCreator issues a numbered token per session and logs the members.
type fakeSessionCreator struct {
	members []string
	err     error
}

func (f *fakeSessionCreator) CreateSessionFor(_ context.Context, memberID string) (usecase.Tokens, error) {
	f.members = append(f.members, memberID)
	if f.err != nil {
		return usecase.Tokens{}, f.err
	}
	n := len(f.members)
	return usecase.Tokens{
		Session: fmt.Sprintf("session-token-%d", n), Refresh: fmt.Sprintf("refresh-token-%d", n),
	}, nil
}

// fakeSignOuter records the sign-ins it is asked to revoke.
type fakeSignOuter struct {
	signedOut []usecase.Tokens
	err       error
}

func (f *fakeSignOuter) SignOut(_ context.Context, session, refresh string) error {
	f.signedOut = append(f.signedOut, usecase.Tokens{Session: session, Refresh: refresh})
	return f.err
}

type githubEnv struct {
	fake     *githubfake.Server
	accounts *linkedAccounts
	sessions *fakeSessionCreator
	previous *fakeSignOuter
	mux      http.Handler
}

func newGitHubEnv(t *testing.T) githubEnv {
	t.Helper()
	fake := &githubfake.Server{Code: testCode, Verifier: testVerifier, Token: testToken, UserID: 12345}
	srv := httptest.NewServer(fake.Handler())
	t.Cleanup(srv.Close)

	client := github.NewClient("client-id", "client-secret", "https://blog.example")
	client.BaseURL, client.APIBaseURL = srv.URL, srv.URL
	accounts, sessions := &linkedAccounts{}, &fakeSessionCreator{}
	previous := &fakeSignOuter{}
	l := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewProviderHandler(usecase.ProviderGitHub, ProviderDeps{
		Limiter:  fakeLimiter{allow: true},
		Provider: client,
		Previous: previous,
		Service:  usecase.NewOAuthService(client, linkedMembers{}, accounts, directTx{}, nil, sessions),
		Errors: httperr.New(l,
			httperr.Mapping{Err: authdomain.ErrOAuthCallback, Status: http.StatusBadRequest}),
	})
	mux := http.NewServeMux()
	h.Register(mux)
	return githubEnv{fake: fake, accounts: accounts, sessions: sessions, previous: previous, mux: mux}
}

func (e githubEnv) callback(query url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, "/auth/github/callback?"+query.Encode(), nil)
	for _, c := range cookies {
		r.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, r)
	return rec
}

func stateCookie(value string) *http.Cookie {
	return &http.Cookie{Name: "oauth_github", Value: value}
}

// onlyCookie returns the single cookie the response sets.
func onlyCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("got %d cookies, want 1: %v", len(cookies), cookies)
	}
	return cookies[0]
}

func assertHardened(t *testing.T, c *http.Cookie, maxAge int) {
	t.Helper()
	assertStateCookie(t, c, "github", maxAge)
}

// assertStateCookie checks the name, scope and attributes of a provider's state
// cookie.
func assertStateCookie(t *testing.T, c *http.Cookie, provider string, maxAge int) {
	t.Helper()
	name, path := "oauth_"+provider, "/auth/"+provider
	if c.Name != name || c.Path != path || c.MaxAge != maxAge ||
		!c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Domain != "" {
		t.Fatalf("cookie = %+v, want %s HttpOnly Secure Lax Path=%s MaxAge=%d", c, name, path, maxAge)
	}
}

// cookieNamed returns the response's one cookie of that name.
func cookieNamed(t *testing.T, rec *httptest.ResponseRecorder, name string) *http.Cookie {
	t.Helper()
	var found []*http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			found = append(found, c)
		}
	}
	if len(found) != 1 {
		t.Fatalf("got %d %q cookies, want 1", len(found), name)
	}
	return found[0]
}

// assertCleared checks that the state cookie is cleared and, because it must be
// the only cookie, that the response signs nobody in.
func assertCleared(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	assertStateCleared(t, onlyCookie(t, rec))
}

func assertStateCleared(t *testing.T, c *http.Cookie) {
	t.Helper()
	assertHardened(t, c, -1)
	if c.Value != "" {
		t.Fatalf("cleared cookie still has a value")
	}
}

func TestCallback_RejectsStateMismatch(t *testing.T) {
	good := stateCookie(testState + "." + testVerifier)
	tests := []struct {
		name   string
		query  url.Values
		cookie *http.Cookie
	}{
		{"wrong state", url.Values{"state": {"other-state"}, "code": {testCode}}, good},
		{"state prefix", url.Values{"state": {"test"}, "code": {testCode}}, good},
		{"missing state", url.Values{"code": {testCode}}, good},
		{"missing cookie", url.Values{"state": {testState}, "code": {testCode}}, nil},
		{"empty state matches empty cookie state", url.Values{"state": {""}, "code": {testCode}}, stateCookie("." + testVerifier)},
		{"cookie without verifier", url.Values{"state": {testState}, "code": {testCode}}, stateCookie(testState)},
		{"missing code", url.Values{"state": {testState}, "error": {"access_denied"}}, good},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newGitHubEnv(t)
			var cookies []*http.Cookie
			if tt.cookie != nil {
				cookies = append(cookies, tt.cookie)
			}
			rec := e.callback(tt.query, cookies...)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", rec.Code)
			}
			if n := e.fake.TokenRequests(); n != 0 {
				t.Fatalf("token endpoint got %d requests, want 0", n)
			}
			assertCleared(t, rec)
		})
	}
}

func TestCallback_SetsSessionCookie(t *testing.T) {
	e := newGitHubEnv(t)
	query := url.Values{"state": {testState}, "code": {testCode}}
	// A session cookie the browser already holds must not survive sign-in.
	rec := e.callback(query, stateCookie(testState+"."+testVerifier),
		&http.Cookie{Name: middleware.SessionCookie, Value: "planted-token"})

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("got %d to %q, want 303 to /", rec.Code, rec.Header().Get("Location"))
	}
	if n := len(rec.Result().Cookies()); n != 3 {
		t.Fatalf("got %d cookies, want session, refresh and the cleared state cookie", n)
	}
	assertStateCleared(t, cookieNamed(t, rec, "oauth_github"))

	c := cookieNamed(t, rec, middleware.SessionCookie)
	maxAge := int(usecase.SessionTTL / time.Second)
	if c.Value != "session-token-1" || c.Path != "/" || c.MaxAge != maxAge || c.Domain != "" ||
		!c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode {
		t.Fatalf("session cookie = %+v, want the new token, HttpOnly Secure Lax Path=/ MaxAge=%d", c, maxAge)
	}
	rc := cookieNamed(t, rec, middleware.RefreshCookie)
	maxAge = int(usecase.RefreshTTL / time.Second)
	if rc.Value != "refresh-token-1" || rc.Path != "/" || rc.MaxAge != maxAge || rc.Domain != "" ||
		!rc.HttpOnly || !rc.Secure || rc.SameSite != http.SameSiteLaxMode {
		t.Fatalf("refresh cookie = %+v, want the new token, HttpOnly Secure Lax Path=/ MaxAge=%d", rc, maxAge)
	}
	if len(e.sessions.members) != 1 || e.sessions.members[0] != testMemberID.String() {
		t.Fatalf("sessions created for %v, want one for the linked member", e.sessions.members)
	}
	if n := e.fake.TokenRequests(); n != 1 {
		t.Fatalf("token endpoint got %d requests, want 1", n)
	}
	assertNoAccessToken(t, rec)
}

// assertNoAccessToken checks that no header and no body byte holds the token.
func assertNoAccessToken(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	var all strings.Builder
	if err := rec.Result().Header.Write(&all); err != nil {
		t.Fatalf("write headers: %v", err)
	}
	all.WriteString(rec.Body.String())
	if strings.Contains(all.String(), testToken) {
		t.Fatalf("response leaks the access token")
	}
}

func TestCallback_FailureSetsNoSession(t *testing.T) {
	tests := []struct {
		name         string
		cookie       string
		setup        func(githubEnv)
		wantStatus   int
		wantSessions int // attempts; the failing one stores nothing
	}{
		{"rejected state", "other-state." + testVerifier, func(githubEnv) {}, http.StatusBadRequest, 0},
		{
			"exchange fails", testState + ".wrong-verifier",
			func(githubEnv) {}, http.StatusInternalServerError, 0,
		},
		{
			"profile fails", testState + "." + testVerifier,
			func(e githubEnv) { e.fake.UserID = 0 }, http.StatusInternalServerError, 0,
		},
		{
			"link fails", testState + "." + testVerifier,
			func(e githubEnv) { e.accounts.err = errBoom }, http.StatusInternalServerError, 0,
		},
		{
			"session fails", testState + "." + testVerifier,
			func(e githubEnv) { e.sessions.err = errBoom }, http.StatusInternalServerError, 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newGitHubEnv(t)
			tt.setup(e)
			rec := e.callback(url.Values{"state": {testState}, "code": {testCode}}, stateCookie(tt.cookie))
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			assertCleared(t, rec) // the only cookie, so no session cookie
			if n := len(e.sessions.members); n != tt.wantSessions {
				t.Fatalf("session attempts = %d, want %d", n, tt.wantSessions)
			}
			assertNoAccessToken(t, rec)
		})
	}
}

func TestCallback_StateIsSingleUse(t *testing.T) {
	e := newGitHubEnv(t)
	query := url.Values{"state": {testState}, "code": {testCode}}
	cookie := stateCookie(testState + "." + testVerifier)

	first := e.callback(query, cookie)
	if first.Code != http.StatusSeeOther {
		t.Fatalf("first status = %d, want 303", first.Code)
	}
	assertStateCleared(t, cookieNamed(t, first, "oauth_github"))

	// A browser drops the cleared cookie, so its replay never reaches GitHub.
	replay := e.callback(query)
	if replay.Code != http.StatusBadRequest || e.fake.TokenRequests() != 1 {
		t.Fatalf("replay without cookie: status = %d, token requests = %d, want 400 and 1",
			replay.Code, e.fake.TokenRequests())
	}
	assertCleared(t, replay)

	// A client that keeps the cookie anyway fails on the single-use code.
	forced := e.callback(query, cookie)
	if forced.Code < http.StatusBadRequest {
		t.Fatalf("replay with the same cookie: status = %d, want an error", forced.Code)
	}
	assertNoAccessToken(t, forced)
	assertCleared(t, forced)
}

func TestStart_SetsHardenedStateCookie(t *testing.T) {
	e := newGitHubEnv(t)
	r := httptest.NewRequest(http.MethodGet, "/auth/github", nil)
	r.Host = "evil.example" // the redirect URI must not follow the request host
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, r)

	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rec.Code)
	}
	c := onlyCookie(t, rec)
	assertHardened(t, c, 600)
	state, verifier, ok := strings.Cut(c.Value, ".")
	if !ok || len(state) < 43 || len(verifier) < 43 || state == verifier {
		t.Fatalf("cookie value is not two random tokens joined by a dot")
	}

	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse location: %v", err)
	}
	if !strings.HasSuffix(loc.Path, "/login/oauth/authorize") {
		t.Fatalf("location path = %q", loc.Path)
	}
	want := map[string]string{
		"client_id":             "client-id",
		"redirect_uri":          "https://blog.example/auth/github/callback",
		"scope":                 "read:user user:email",
		"state":                 state,
		"code_challenge":        oauth.Challenge(verifier),
		"code_challenge_method": "S256",
	}
	q := loc.Query()
	for k, v := range want {
		if q.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, q.Get(k), v)
		}
	}
	if len(q) != len(want) {
		t.Errorf("query has %d parameters, want %d: %v", len(q), len(want), q)
	}
}
