package authhttp

import (
	"crypto/rand"
	"crypto/rsa"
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
	"github.com/s09z/go-members-blog/internal/infrastructure/clock"
	"github.com/s09z/go-members-blog/internal/infrastructure/google"
	googlefake "github.com/s09z/go-members-blog/test/fakes/google"
)

type googleEnv struct {
	fake     *googlefake.Server
	sessions *fakeSessionCreator
	mux      *http.ServeMux
}

func newKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	return key
}

func newGoogleEnv(t *testing.T) googleEnv {
	t.Helper()
	fake := &googlefake.Server{Code: testCode, Verifier: testVerifier, Key: newKey(t)}
	srv := httptest.NewServer(fake.Handler())
	t.Cleanup(srv.Close)

	client := google.NewClient("client-id", "client-secret", "https://blog.example", clock.System{})
	client.TokenBaseURL, client.CertsBaseURL = srv.URL, srv.URL
	sessions := &fakeSessionCreator{}
	l := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewProviderHandler(usecase.ProviderGoogle, ProviderDeps{
		Limiter:  fakeLimiter{allow: true},
		Provider: client,
		Previous: &fakeSignOuter{},
		Service:  usecase.NewOAuthService(client, linkedMembers{}, &linkedAccounts{}, directTx{}, nil, sessions),
		Errors: httperr.New(l,
			httperr.Mapping{Err: authdomain.ErrOAuthCallback, Status: http.StatusBadRequest}),
	})
	mux := http.NewServeMux()
	h.Register(mux)
	return googleEnv{fake: fake, sessions: sessions, mux: mux}
}

func serveGet(mux http.Handler, target string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, target, nil)
	for _, c := range cookies {
		r.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, r)
	return rec
}

// start begins an attempt and primes the fake to answer it. It returns what the
// browser brings back to the callback: the query and the state cookie.
func (e googleEnv) start(t *testing.T) (url.Values, *http.Cookie) {
	t.Helper()
	rec := serveGet(e.mux, "/auth/google")
	c := onlyCookie(t, rec)
	state, verifier, _ := strings.Cut(c.Value, ".")
	location, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse location: %v", err)
	}
	e.fake.Verifier = verifier
	e.fake.Claims = map[string]any{
		"iss": "https://accounts.google.com", "aud": "client-id", "sub": "12345",
		"exp": time.Now().Add(time.Hour).Unix(), "nonce": location.Query().Get("nonce"),
		"email": "reader@example.com", "email_verified": true, "hd": "example.com",
	}
	return url.Values{"state": {state}, "code": {testCode}}, &http.Cookie{Name: c.Name, Value: c.Value}
}

func TestGoogle_StartSetsHardenedStateCookie(t *testing.T) {
	e := newGoogleEnv(t)
	r := httptest.NewRequest(http.MethodGet, "/auth/google", nil)
	r.Host = "evil.example" // the redirect URI must not follow the request host
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, r)

	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rec.Code)
	}
	assertStateCookie(t, onlyCookie(t, rec), "google", 600)
	location, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse location: %v", err)
	}
	if got := location.Query().Get("redirect_uri"); got != "https://blog.example/auth/google/callback" {
		t.Fatalf("redirect_uri = %q", got)
	}
}

func TestGoogle_CallbackSetsSessionCookie(t *testing.T) {
	e := newGoogleEnv(t)
	query, cookie := e.start(t)

	rec := serveGet(e.mux, "/auth/google/callback?"+query.Encode(), cookie)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("got %d to %q, want 303 to /", rec.Code, rec.Header().Get("Location"))
	}
	assertStateCookie(t, cookieNamed(t, rec, "oauth_google"), "google", -1)
	if got := cookieNamed(t, rec, middleware.SessionCookie).Value; got != "session-token-1" {
		t.Fatalf("session cookie = %q", got)
	}
	if got := cookieNamed(t, rec, middleware.RefreshCookie).Value; got != "refresh-token-1" {
		t.Fatalf("refresh cookie = %q", got)
	}
}

func TestGoogle_RejectsBadIDTokenSignature(t *testing.T) {
	e := newGoogleEnv(t)
	query, cookie := e.start(t)
	e.fake.SigningKey = newKey(t) // same kid and claims, another key

	rec := serveGet(e.mux, "/auth/google/callback?"+query.Encode(), cookie)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if e.fake.TokenRequests() != 1 || len(e.sessions.members) != 0 {
		t.Fatalf("token requests = %d, sessions = %d, want 1 and 0", e.fake.TokenRequests(), len(e.sessions.members))
	}
	assertStateCookie(t, onlyCookie(t, rec), "google", -1)
}

type providerUnderTest struct {
	name          string
	mux           http.Handler
	tokenRequests func() int
}

func bothProviders(t *testing.T) []providerUnderTest {
	t.Helper()
	gh, gg := newGitHubEnv(t), newGoogleEnv(t)
	return []providerUnderTest{
		{"github", gh.mux, gh.fake.TokenRequests},
		{"google", gg.mux, gg.fake.TokenRequests},
	}
}

func TestGoogle_StateCheckSameAsGitHub(t *testing.T) {
	const good = testState + "." + testVerifier
	tests := []struct {
		name   string
		query  url.Values
		cookie string // empty = no cookie
	}{
		{"wrong state", url.Values{"state": {"other-state"}, "code": {testCode}}, good},
		{"state prefix", url.Values{"state": {"test"}, "code": {testCode}}, good},
		{"missing state", url.Values{"code": {testCode}}, good},
		{"missing cookie", url.Values{"state": {testState}, "code": {testCode}}, ""},
		{"empty state matches empty cookie state", url.Values{"state": {""}, "code": {testCode}}, "." + testVerifier},
		{"cookie without verifier", url.Values{"state": {testState}, "code": {testCode}}, testState},
		{"missing code", url.Values{"state": {testState}, "error": {"access_denied"}}, good},
	}
	for _, tt := range tests {
		for _, p := range bothProviders(t) {
			t.Run(p.name+"/"+tt.name, func(t *testing.T) {
				var cookies []*http.Cookie
				if tt.cookie != "" {
					cookies = append(cookies, &http.Cookie{Name: "oauth_" + p.name, Value: tt.cookie})
				}
				rec := serveGet(p.mux, "/auth/"+p.name+"/callback?"+tt.query.Encode(), cookies...)
				if rec.Code != http.StatusBadRequest {
					t.Fatalf("status = %d, want 400", rec.Code)
				}
				if n := p.tokenRequests(); n != 0 {
					t.Fatalf("token endpoint got %d requests, want 0", n)
				}
				assertStateCookie(t, onlyCookie(t, rec), p.name, -1)
			})
		}
	}
}

func TestGoogle_StateIsSingleUse(t *testing.T) {
	e := newGoogleEnv(t)
	query, cookie := e.start(t)
	target := "/auth/google/callback?" + query.Encode()

	if first := serveGet(e.mux, target, cookie); first.Code != http.StatusSeeOther {
		t.Fatalf("first status = %d, want 303", first.Code)
	}
	// A browser drops the cleared cookie, so its replay never reaches Google.
	if replay := serveGet(e.mux, target); replay.Code != http.StatusBadRequest || e.fake.TokenRequests() != 1 {
		t.Fatalf("replay: status = %d, token requests = %d, want 400 and 1", replay.Code, e.fake.TokenRequests())
	}
	// A client that keeps the cookie anyway fails on the single-use code.
	forced := serveGet(e.mux, target, cookie)
	if forced.Code < http.StatusBadRequest || len(e.sessions.members) != 1 {
		t.Fatalf("forced replay: status = %d, sessions = %d, want an error and 1", forced.Code, len(e.sessions.members))
	}
}

func TestCallback_RejectsOtherProvidersStateCookie(t *testing.T) {
	providers := bothProviders(t)
	for i, p := range providers {
		other := providers[1-i]
		t.Run(other.name+" cookie at "+p.name, func(t *testing.T) {
			cookie := &http.Cookie{Name: "oauth_" + other.name, Value: testState + "." + testVerifier}
			query := url.Values{"state": {testState}, "code": {testCode}}

			rec := serveGet(p.mux, "/auth/"+p.name+"/callback?"+query.Encode(), cookie)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", rec.Code)
			}
			if p.tokenRequests() != 0 || other.tokenRequests() != 0 {
				t.Fatalf("token requests = %d and %d, want 0", p.tokenRequests(), other.tokenRequests())
			}
			// Only this provider's cookie is cleared.
			assertStateCookie(t, onlyCookie(t, rec), p.name, -1)
		})
	}
}
