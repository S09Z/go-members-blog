package authhttp

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	"github.com/s09z/go-members-blog/internal/auth/usecase"
	"github.com/s09z/go-members-blog/internal/delivery/http/httperr"
	"github.com/s09z/go-members-blog/internal/infrastructure/github"
	githubfake "github.com/s09z/go-members-blog/test/fakes/github"
)

const (
	testState    = "test-state"
	testVerifier = "test-verifier"
	testCode     = "test-code"
	testToken    = "gho_test_access_token"
)

type githubEnv struct {
	fake *githubfake.Server
	mux  http.Handler
}

func newGitHubEnv(t *testing.T) githubEnv {
	t.Helper()
	fake := &githubfake.Server{Code: testCode, Verifier: testVerifier, Token: testToken}
	srv := httptest.NewServer(fake.Handler())
	t.Cleanup(srv.Close)

	client := github.NewClient("client-id", "client-secret", "https://blog.example")
	client.BaseURL = srv.URL
	l := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewGitHubHandler(GitHubDeps{
		Provider: client,
		// The callback does not link accounts yet, so it needs no storage.
		Service: usecase.NewGitHubService(client, nil, nil, nil, nil),
		Errors: httperr.New(l,
			httperr.Mapping{Err: authdomain.ErrOAuthCallback, Status: http.StatusBadRequest}),
	})
	mux := http.NewServeMux()
	h.Register(mux)
	return githubEnv{fake: fake, mux: mux}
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
	if c.Name != "oauth_github" || c.Path != "/auth/github" || c.MaxAge != maxAge ||
		!c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Domain != "" {
		t.Fatalf("cookie = %+v, want oauth_github HttpOnly Secure Lax Path=/auth/github MaxAge=%d", c, maxAge)
	}
}

func assertCleared(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	c := onlyCookie(t, rec)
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

func TestCallback_ExchangesCodeWithoutSigningIn(t *testing.T) {
	e := newGitHubEnv(t)
	rec := e.callback(url.Values{"state": {testState}, "code": {testCode}},
		stateCookie(testState+"."+testVerifier))
	if rec.Code != http.StatusOK || rec.Body.String() != "github token ok" {
		t.Fatalf("got %d %q, want 200 \"github token ok\"", rec.Code, rec.Body.String())
	}
	if n := e.fake.TokenRequests(); n != 1 {
		t.Fatalf("token endpoint got %d requests, want 1", n)
	}
	// The only cookie is the cleared state cookie: no session yet (Task 6).
	assertCleared(t, rec)
}

func TestCallback_StateIsSingleUse(t *testing.T) {
	e := newGitHubEnv(t)
	query := url.Values{"state": {testState}, "code": {testCode}}
	cookie := stateCookie(testState + "." + testVerifier)

	first := e.callback(query, cookie)
	if first.Code != http.StatusOK {
		t.Fatalf("first status = %d, want 200", first.Code)
	}
	assertCleared(t, first)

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
	if strings.Contains(forced.Body.String(), testToken) {
		t.Fatalf("response leaks the access token")
	}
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
		"code_challenge":        github.Challenge(verifier),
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
