package httperr_test

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/s09z/go-members-blog/internal/delivery/http/httperr"
	postdomain "github.com/s09z/go-members-blog/internal/post/domain"
)

func newRenderer() *httperr.Renderer {
	return httperr.New(slog.New(slog.NewTextHandler(io.Discard, nil)),
		httperr.Mapping{Err: postdomain.ErrNotFound, Status: http.StatusNotFound})
}

func TestRender_MapsKnownError(t *testing.T) {
	rec := httptest.NewRecorder()
	wrapped := fmt.Errorf("read post: %w", postdomain.ErrNotFound)
	newRenderer().Render(rec, httptest.NewRequest(http.MethodGet, "/", nil), wrapped)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestRender_MappingMessage(t *testing.T) {
	tests := []struct {
		name    string
		message string
		want    string
	}{
		{"replaces the default text", "Please start again.", "400 · Please start again."},
		{"empty keeps the default text", "", "400 · Bad Request"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sentinel := errors.New("internal detail")
			r := httperr.New(slog.New(slog.NewTextHandler(io.Discard, nil)),
				httperr.Mapping{Err: sentinel, Status: http.StatusBadRequest, Message: tt.message})
			rec := httptest.NewRecorder()
			r.Render(rec, httptest.NewRequest(http.MethodGet, "/", nil), fmt.Errorf("do thing: %w", sentinel))
			body := rec.Body.String()
			if rec.Code != http.StatusBadRequest || !strings.Contains(body, tt.want) {
				t.Fatalf("got %d, body without %q: %s", rec.Code, tt.want, body)
			}
			if strings.Contains(body, "internal detail") {
				t.Fatal("internal error text must not reach the page")
			}
		})
	}
}

func TestRender_UnknownErrorIs500WithoutDetails(t *testing.T) {
	rec := httptest.NewRecorder()
	newRenderer().Render(rec, httptest.NewRequest(http.MethodGet, "/", nil), errors.New("pq: password authentication failed for user blog"))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "password authentication") {
		t.Fatal("internal error text must not reach the page")
	}
}

func TestNotFound_RendersHTMLPage(t *testing.T) {
	rec := httptest.NewRecorder()
	newRenderer().NotFound(rec, httptest.NewRequest(http.MethodGet, "/nope", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("Content-Type = %q", ct)
	}
}
