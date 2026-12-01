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
