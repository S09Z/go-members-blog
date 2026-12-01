// Package posthttp is the HTTP delivery layer of the post feature.
package posthttp

import (
	"bytes"
	"net/http"

	"github.com/a-h/templ"

	delivery "github.com/s09z/go-members-blog/internal/delivery/http"
	"github.com/s09z/go-members-blog/internal/delivery/http/httperr"
	postviews "github.com/s09z/go-members-blog/internal/post/delivery/http/views"
	"github.com/s09z/go-members-blog/internal/post/usecase"
)

// Handler serves the post index and post pages.
type Handler struct {
	svc  *usecase.Service
	errs *httperr.Renderer
}

// New returns a Handler.
func New(svc *usecase.Service, errs *httperr.Renderer) *Handler {
	return &Handler{svc: svc, errs: errs}
}

// Register mounts the post routes.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", h.index)
	mux.HandleFunc("GET /posts/{slug}", h.show)
}

func (h *Handler) index(w http.ResponseWriter, r *http.Request) {
	posts, err := h.svc.List(r.Context())
	if err != nil {
		h.errs.Render(w, r, err)
		return
	}
	h.render(w, r, postviews.Index(posts, delivery.ViewerFrom(r.Context())))
}

func (h *Handler) show(w http.ResponseWriter, r *http.Request) {
	viewer := delivery.ViewerFrom(r.Context())
	v, err := h.svc.Read(r.Context(), r.PathValue("slug"), viewer)
	if err != nil {
		h.errs.Render(w, r, err) // ErrNotFound → 404 via the mapping in main
		return
	}
	h.render(w, r, postviews.Show(v, viewer))
}

// render writes the component to a buffer first so a template error becomes
// a clean 500 page instead of a half-written response.
func (h *Handler) render(w http.ResponseWriter, r *http.Request, c templ.Component) {
	var buf bytes.Buffer
	if err := c.Render(r.Context(), &buf); err != nil {
		h.errs.Render(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}
