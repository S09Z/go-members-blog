package delivery_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	"github.com/s09z/go-members-blog/internal/auth/usecase"
	delivery "github.com/s09z/go-members-blog/internal/delivery/http"
	"github.com/s09z/go-members-blog/internal/delivery/http/httperr"
	"github.com/s09z/go-members-blog/internal/delivery/http/middleware"
	"github.com/s09z/go-members-blog/internal/delivery/http/views"
	member "github.com/s09z/go-members-blog/internal/member/domain"
)

func newRouter(mods ...delivery.Module) http.Handler {
	l := slog.New(slog.NewTextHandler(io.Discard, nil))
	return delivery.NewRouter(delivery.RouterDeps{
		Logger: l, Errors: httperr.New(l), Modules: mods,
		Health: func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") },
	})
}

func TestRouter_StaticHasLongCache(t *testing.T) {
	rec := httptest.NewRecorder()
	newRouter().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/static/app.css", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Fatalf("Cache-Control = %q, want immutable", cc)
	}
}

func TestLayout_AssetURLsAreFingerprinted(t *testing.T) {
	rec := httptest.NewRecorder()
	_ = views.Layout("T", nil).Render(httptest.NewRequest(http.MethodGet, "/", nil).Context(), rec)
	body := rec.Body.String()
	for _, want := range []string{`/static/app.css?v=`, `/static/htmx.min.js?v=`} {
		if !strings.Contains(body, want) {
			t.Errorf("layout must reference %s (immutable cache needs a changing URL)", want)
		}
	}
}

func TestRouter_UnknownPath404Page(t *testing.T) {
	rec := httptest.NewRecorder()
	newRouter().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/no/such/page", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "<html") {
		t.Fatal("expected the HTML error page")
	}
	if rec.Header().Get("Content-Security-Policy") == "" {
		t.Fatal("404 page must carry security headers")
	}
}

func TestRouter_Healthz(t *testing.T) {
	rec := httptest.NewRecorder()
	newRouter().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
		t.Fatalf("healthz = %d %q", rec.Code, rec.Body.String())
	}
}

type hello struct{}

func (hello) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /hello", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "hi") })
}

func TestRouter_MountsModules(t *testing.T) {
	rec := httptest.NewRecorder()
	newRouter(hello{}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/hello", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "hi" {
		t.Fatalf("module route = %d %q", rec.Code, rec.Body.String())
	}
}

func TestRouter_StaticRejectsOddNames(t *testing.T) {
	for _, name := range []string{"missing.css", "..%2f..%2fgo.mod", "%2e%2e", "app.css%2f..%2fhtmx.min.js"} {
		rec := httptest.NewRecorder()
		newRouter().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/static/"+name, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("/static/%s = %d, want 404", name, rec.Code)
		}
		if strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
			t.Errorf("/static/%s: error responses must not be cached as immutable", name)
		}
	}
}

func TestRouter_RunsSessionMiddleware(t *testing.T) {
	l := slog.New(slog.NewTextHandler(io.Discard, nil))
	called := false
	h := delivery.NewRouter(delivery.RouterDeps{
		Logger: l, Errors: httperr.New(l),
		Health: func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") },
		Session: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				next.ServeHTTP(w, r)
			})
		},
	})
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if !called {
		t.Fatal("session middleware not applied")
	}
}

// countingAuth finds no session and renews every refresh token.
type countingAuth struct{ authenticated, refreshed int }

func (a *countingAuth) Authenticate(context.Context, string) (member.Member, error) {
	a.authenticated++
	return member.Member{}, authdomain.ErrSessionNotFound
}

func (a *countingAuth) Refresh(context.Context, string) (usecase.Renewal, error) {
	a.refreshed++
	return usecase.Renewal{Tokens: usecase.Tokens{Session: "s2", Refresh: "r2"}}, nil
}

// Responses that may be cached must never rotate a token or carry a cookie.
func TestStatic_NeverRenews(t *testing.T) {
	l := slog.New(slog.NewTextHandler(io.Discard, nil))
	auth := &countingAuth{}
	h := delivery.NewRouter(delivery.RouterDeps{
		Logger: l, Errors: httperr.New(l),
		Health:  func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") },
		Session: middleware.Session(auth),
	})
	serve := func(method, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.AddCookie(&http.Cookie{Name: middleware.SessionCookie, Value: "stale"})
		r.AddCookie(&http.Cookie{Name: middleware.RefreshCookie, Value: "r1"})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}

	for _, method := range []string{http.MethodGet, http.MethodHead} {
		for _, path := range []string{"/static/app.css", "/static/htmx.min.js", "/static/missing.css", "/healthz"} {
			rec := serve(method, path)
			if auth.authenticated != 0 || auth.refreshed != 0 {
				t.Fatalf("%s %s read the tokens", method, path)
			}
			if got := rec.Header().Values("Set-Cookie"); len(got) != 0 {
				t.Errorf("%s %s sets %d cookies", method, path, len(got))
			}
		}
	}

	// The same cookies do renew on a page.
	rec := serve(http.MethodGet, "/")
	if auth.refreshed != 1 || len(rec.Result().Cookies()) != 2 {
		t.Fatalf("page: refreshed %d, cookies %d; want 1 and 2", auth.refreshed, len(rec.Result().Cookies()))
	}
}

// Pages depend on who is asking, so nothing that passes the session middleware
// may be stored. Static files and the health check keep their own caching.
func TestRouter_CacheControl(t *testing.T) {
	l := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := delivery.NewRouter(delivery.RouterDeps{
		Logger: l, Errors: httperr.New(l), Modules: []delivery.Module{hello{}},
		Health:  func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") },
		Session: middleware.Session(&countingAuth{}),
	})
	tests := []struct {
		name, path string
		status     int
		want       string
	}{
		{"page", "/hello", http.StatusOK, "no-store"},
		{"unknown path", "/no/such/page", http.StatusNotFound, "no-store"},
		{"static asset", "/static/app.css", http.StatusOK, "public, max-age=31536000, immutable"},
		{"health check", "/healthz", http.StatusOK, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))
			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d", rec.Code, tt.status)
			}
			if got := rec.Header().Get("Cache-Control"); got != tt.want {
				t.Fatalf("Cache-Control = %q, want %q", got, tt.want)
			}
		})
	}
}
