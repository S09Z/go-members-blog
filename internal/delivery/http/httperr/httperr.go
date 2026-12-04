// Package httperr is the one place where errors become HTTP responses.
package httperr

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/s09z/go-members-blog/internal/delivery/http/views"
)

// Mapping ties a (sentinel) error to the HTTP status it should produce.
type Mapping struct {
	Err    error
	Status int
	// Message, if set, replaces the default page text. It is shown to the
	// visitor, so it must be fixed text, never an error's own.
	Message string
}

// Renderer turns errors into error pages.
type Renderer struct {
	logger   *slog.Logger
	mappings []Mapping
}

// New returns a Renderer. Errors matching no mapping become 500.
func New(l *slog.Logger, m ...Mapping) *Renderer {
	return &Renderer{logger: l, mappings: m}
}

// Render writes the error page for err. Internal error text is logged, never
// shown.
func (r *Renderer) Render(w http.ResponseWriter, req *http.Request, err error) {
	status, text := http.StatusInternalServerError, ""
	for _, m := range r.mappings {
		if errors.Is(err, m.Err) {
			status, text = m.Status, m.Message
			break
		}
	}
	if status >= http.StatusInternalServerError {
		r.logger.Error("request failed", "path", req.URL.Path, "request_id", w.Header().Get("X-Request-ID"), "error", err)
	}
	r.write(w, req, status, text)
}

// NotFound writes the 404 page.
func (r *Renderer) NotFound(w http.ResponseWriter, req *http.Request) {
	r.write(w, req, http.StatusNotFound, "")
}

// write sends the error page; an empty text means the status's default one.
func (r *Renderer) write(w http.ResponseWriter, req *http.Request, status int, text string) {
	if text == "" {
		text = message(status)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	// The request ID header is set by middleware.RequestID before handlers run.
	_ = views.ErrorPage(status, text, w.Header().Get("X-Request-ID")).Render(req.Context(), w)
}

func message(status int) string {
	switch status {
	case http.StatusNotFound:
		return "Page not found"
	case http.StatusInternalServerError:
		return "Something went wrong"
	default:
		return http.StatusText(status)
	}
}
