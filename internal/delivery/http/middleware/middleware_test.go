package middleware_test

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/s09z/go-members-blog/internal/delivery/http/httperr"
	"github.com/s09z/go-members-blog/internal/delivery/http/middleware"
	"github.com/s09z/go-members-blog/internal/delivery/http/views"
)

func discard() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func ok(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") }

func TestSecurityHeaders_SetOnEveryResponse(t *testing.T) {
	notFound := func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "nope", http.StatusNotFound) }
	for name, h := range map[string]http.HandlerFunc{"200": ok, "404": notFound} {
		rec := httptest.NewRecorder()
		middleware.SecurityHeaders(h).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

		csp := rec.Header().Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'self'", "frame-ancestors 'none'", "base-uri 'none'", "form-action 'self'", "script-src 'self' 'nonce-"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: CSP %q missing %q", name, csp, want)
			}
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options = %q", name, got)
		}
		if got := rec.Header().Get("Referrer-Policy"); got != "strict-origin-when-cross-origin" {
			t.Errorf("%s: Referrer-Policy = %q", name, got)
		}
	}
}

var nonceInCSP = regexp.MustCompile(`'nonce-([A-Za-z0-9+/=_-]+)'`)

func renderLayout(t *testing.T) (nonce, body string) {
	t.Helper()
	h := middleware.SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = views.Layout("T", nil).Render(r.Context(), w)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	m := nonceInCSP.FindStringSubmatch(rec.Header().Get("Content-Security-Policy"))
	if m == nil {
		t.Fatalf("no nonce in CSP: %q", rec.Header().Get("Content-Security-Policy"))
	}
	return m[1], rec.Body.String()
}

func TestSecurityHeaders_NonceMatchesScriptTag(t *testing.T) {
	n1, body := renderLayout(t)
	if !strings.Contains(body, `nonce="`+n1+`"`) {
		t.Fatalf("script tag must carry the CSP nonce %q; body:\n%s", n1, body)
	}
	n2, _ := renderLayout(t)
	if n1 == n2 {
		t.Fatal("nonce must differ between requests")
	}
}

func TestCrossOrigin_RejectsCrossSitePOST(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/x", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rec := httptest.NewRecorder()
	middleware.CrossOrigin(http.HandlerFunc(ok)).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestCrossOrigin_AllowsSameOriginPOST(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/x", nil)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	rec := httptest.NewRecorder()
	middleware.CrossOrigin(http.HandlerFunc(ok)).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}

func TestRecover_HidesStack(t *testing.T) {
	errs := httperr.New(discard())
	boom := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("kaboom-secret") })
	h := middleware.RequestID(middleware.SecurityHeaders(middleware.Recover(discard(), errs)(boom)))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	id := rec.Header().Get("X-Request-ID")
	body := rec.Body.String()
	if id == "" || !strings.Contains(body, id) {
		t.Errorf("body should show the request ID %q", id)
	}
	for _, leak := range []string{"goroutine", "kaboom-secret", ".go:"} {
		if strings.Contains(body, leak) {
			t.Errorf("body leaks %q", leak)
		}
	}
	if rec.Header().Get("Content-Security-Policy") == "" {
		t.Error("500 page must still carry security headers")
	}
	if !strings.Contains(body, `nonce="`) {
		t.Error("500 page should carry a valid script nonce")
	}
}

func TestRequestID_SetsHeaderAndContext(t *testing.T) {
	var fromCtx string
	h := middleware.RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fromCtx = middleware.RequestIDFrom(r.Context())
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	id := rec.Header().Get("X-Request-ID")
	if len(id) != 32 || id != fromCtx {
		t.Fatalf("header %q, context %q: want 32 hex chars, equal", id, fromCtx)
	}
}

func TestRequestID_IgnoresClientSuppliedValue(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Request-ID", "attacker\ninjected")
	rec := httptest.NewRecorder()
	middleware.RequestID(http.HandlerFunc(ok)).ServeHTTP(rec, req)
	if got := rec.Header().Get("X-Request-ID"); strings.Contains(got, "attacker") {
		t.Fatalf("client-supplied request ID must not be echoed: %q", got)
	}
}

func TestLogger_OmitsQueryString(t *testing.T) {
	var buf bytes.Buffer
	l := slog.New(slog.NewJSONHandler(&buf, nil))
	h := middleware.RequestID(middleware.Logger(l)(http.HandlerFunc(ok)))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/auth/github/callback?code=SECRETCODE&state=abc", nil))

	out := buf.String()
	if strings.Contains(out, "SECRETCODE") || strings.Contains(out, "state=") {
		t.Fatalf("log line leaks the query string: %s", out)
	}
	for _, want := range []string{`"path":"/auth/github/callback"`, `"status":200`, `"request_id"`} {
		if !strings.Contains(out, want) {
			t.Errorf("log line missing %s: %s", want, out)
		}
	}
}
