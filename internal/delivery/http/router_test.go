package delivery_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	delivery "github.com/s09z/go-members-blog/internal/delivery/http"
	"github.com/s09z/go-members-blog/internal/delivery/http/httperr"
	"github.com/s09z/go-members-blog/internal/delivery/http/views"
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
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if !called {
		t.Fatal("session middleware not applied")
	}
}
