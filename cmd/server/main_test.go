package main

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/s09z/go-members-blog/internal/infrastructure/config"
	"github.com/s09z/go-members-blog/internal/infrastructure/db"
)

func testHandler(t *testing.T) (http.Handler, func()) {
	t.Helper()
	pool := db.NewTestDB(t)
	h, err := newHandler(config.Config{Env: "development"}, pool, slog.New(slog.NewTextHandler(io.Discard, nil)))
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
