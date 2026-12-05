package main

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	"github.com/s09z/go-members-blog/internal/delivery/http/httperr"
	"github.com/s09z/go-members-blog/internal/infrastructure/config"
	"github.com/s09z/go-members-blog/internal/infrastructure/db"
)

func testHandler(t *testing.T) (http.Handler, func()) {
	t.Helper()
	return testHandlerWith(t, config.Config{Env: "development"})
}

func testHandlerWith(t *testing.T, cfg config.Config) (http.Handler, func()) {
	t.Helper()
	pool := db.NewTestDB(t)
	h, err := newHandler(cfg, pool, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("newHandler: %v", err)
	}
	return h, pool.Close
}

func TestHealthz(t *testing.T) {
	h, _ := testHandler(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
		t.Fatalf("healthz = %d %q", rec.Code, rec.Body.String())
	}
}

func TestHealthz_503WhenDatabaseDown(t *testing.T) {
	h, closePool := testHandler(t)
	closePool()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("healthz with closed pool = %d, want 503", rec.Code)
	}
}

func TestNewHandler_ServesIndexAndGatesPaidPost(t *testing.T) {
	h, _ := testHandler(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Welcome to the blog") {
		t.Fatalf("index = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/posts/why-i-cancelled-everything", nil))
	if strings.Contains(rec.Body.String(), "BODY-MARKER-PAID") {
		t.Fatal("paid body leaked through the wired server")
	}
}

func oauthConfig(env string) config.Config {
	return config.Config{
		Env: env, BaseURL: "https://blog.example",
		GitHubClientID: "github-client-id", GitHubClientSecret: "github-client-secret",
		GoogleClientID: "google-client-id", GoogleClientSecret: "google-client-secret",
	}
}

func get(h http.Handler, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

const msgCallbackRejected = "That sign-in attempt could not be completed. Please start again."

func TestProviders_NotFoundOnPreview(t *testing.T) {
	// Credentials are set on purpose: only the environment closes the routes.
	h, _ := testHandlerWith(t, oauthConfig("preview"))
	for _, provider := range []string{"github", "google"} {
		for _, target := range []string{"/auth/" + provider, "/auth/" + provider + "/callback?state=s&code=c"} {
			rec := get(h, target)
			if rec.Code != http.StatusNotFound {
				t.Errorf("GET %s = %d, want 404", target, rec.Code)
			}
			if n := len(rec.Result().Cookies()); n != 0 {
				t.Errorf("GET %s set %d cookies, want 0", target, n)
			}
		}
	}
}

func TestProviderLinks_ShownOnlyWhereProvidersAreMounted(t *testing.T) {
	tests := []struct {
		env   string
		shown bool
	}{
		{"development", true},
		{"production", true},
		{"preview", false},
	}
	for _, tt := range tests {
		t.Run(tt.env, func(t *testing.T) {
			h, _ := testHandlerWith(t, oauthConfig(tt.env))
			for _, page := range []string{"/signin", "/signup"} {
				rec := get(h, page)
				if rec.Code != http.StatusOK {
					t.Fatalf("GET %s = %d, want 200", page, rec.Code)
				}
				for _, href := range []string{`href="/auth/github"`, `href="/auth/google"`} {
					if got := strings.Contains(rec.Body.String(), href); got != tt.shown {
						t.Errorf("GET %s contains %s = %v, want %v", page, href, got, tt.shown)
					}
				}
			}
		})
	}
}

func TestProviders_MountedOutsidePreview(t *testing.T) {
	providers := []struct{ name, authorize string }{
		{"github", "https://github.com/login/oauth/authorize"},
		{"google", "https://accounts.google.com/o/oauth2/v2/auth"},
	}
	for _, env := range []string{"development", "production"} {
		for _, p := range providers {
			t.Run(env+"/"+p.name, func(t *testing.T) {
				h, _ := testHandlerWith(t, oauthConfig(env))
				rec := get(h, "/auth/"+p.name)
				if rec.Code != http.StatusFound {
					t.Fatalf("GET /auth/%s = %d, want 302", p.name, rec.Code)
				}
				loc, err := url.Parse(rec.Header().Get("Location"))
				if err != nil {
					t.Fatalf("parse location: %v", err)
				}
				if got := loc.Scheme + "://" + loc.Host + loc.Path; got != p.authorize {
					t.Fatalf("redirects to %s, want %s", got, p.authorize)
				}
				want := "https://blog.example/auth/" + p.name + "/callback"
				if got := loc.Query().Get("redirect_uri"); got != want {
					t.Fatalf("redirect_uri = %q, want %q", got, want)
				}
				if got := loc.Query().Get("client_id"); got != p.name+"-client-id" {
					t.Fatalf("client_id = %q, want the configured one", got)
				}

				// A callback without a state cookie never reaches the provider;
				// it shows the page the wired error mappings give.
				rec = get(h, "/auth/"+p.name+"/callback?state=s&code=c")
				if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), msgCallbackRejected) {
					t.Fatalf("callback without cookie = %d, want 400 with the start-again message", rec.Code)
				}
			})
		}
	}
}

func TestErrorMappings_OAuthSignInPages(t *testing.T) {
	tests := []struct {
		err     error
		status  int
		message string
	}{
		{
			authdomain.ErrOAuthCallback, http.StatusBadRequest,
			msgCallbackRejected,
		},
		{
			authdomain.ErrOAuthNoVerifiedEmail, http.StatusForbidden,
			"Your account with that provider has no verified email. Verify it there, then try again.",
		},
		{
			authdomain.ErrOAuthEmailUnverified, http.StatusForbidden,
			"An account with this email exists, but its email is not verified. Sign in with its password " +
				"(reset the password if you did not set it), send a new verification email from your account " +
				"page and confirm it, then try again.",
		},
	}
	errs := httperr.New(slog.New(slog.NewTextHandler(io.Discard, nil)), errorMappings()...)
	for _, tt := range tests {
		t.Run(tt.err.Error(), func(t *testing.T) {
			rec := httptest.NewRecorder()
			errs.Render(rec, httptest.NewRequest(http.MethodGet, "/auth/github/callback", nil),
				fmt.Errorf("finish sign-in: %w", tt.err))
			if rec.Code != tt.status || !strings.Contains(rec.Body.String(), tt.message) {
				t.Fatalf("got %d, want %d with %q in: %s", rec.Code, tt.status, tt.message, rec.Body.String())
			}
		})
	}
}

func TestProviders_CallbacksRateLimitedPerClientIP(t *testing.T) {
	cfg := oauthConfig("production")
	cfg.TrustProxyHeaders = true
	h, _ := testHandlerWith(t, cfg)
	// Callbacks without a state cookie are rejected before any provider call.
	callback := func(ip, provider string) int {
		r := httptest.NewRequest(http.MethodGet, "/auth/"+provider+"/callback?state=s&code=c", nil)
		r.Header.Set("X-Forwarded-For", ip)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec.Code
	}

	// The real clock may start a new window midway, so allow up to 21 requests;
	// the first ten are never limited.
	providers := []string{"github", "google"}
	limited := false
	for i := 0; i < 21 && !limited; i++ {
		switch code := callback("203.0.113.1", providers[i%2]); {
		case code == http.StatusTooManyRequests && i >= 10:
			limited = true
		case code != http.StatusBadRequest:
			t.Fatalf("callback %d = %d", i+1, code)
		}
	}
	if !limited {
		t.Fatal("callbacks are never rate limited")
	}
	if code := callback("203.0.113.2", "github"); code != http.StatusBadRequest {
		t.Fatalf("callback from another address = %d, want 400", code)
	}
}
