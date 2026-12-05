package delivery

import (
	"io/fs"
	"log/slog"
	"net/http"
	"strings"

	"github.com/s09z/go-members-blog/internal/delivery/http/httperr"
	"github.com/s09z/go-members-blog/internal/delivery/http/middleware"
	"github.com/s09z/go-members-blog/internal/delivery/http/static"
)

// Module is a feature's set of routes.
type Module interface {
	Register(mux *http.ServeMux)
}

// RouterDeps is everything NewRouter needs.
type RouterDeps struct {
	Logger  *slog.Logger
	Errors  *httperr.Renderer
	Modules []Module
	Health  http.HandlerFunc
	// Session loads the signed-in member into the request context. Optional.
	Session func(http.Handler) http.Handler
}

// NewRouter builds the full handler: RequestID → Logger → SecurityHeaders →
// Recover → CrossOrigin → Session → mux. Recover sits inside SecurityHeaders so error
// pages carry the security headers and a valid script nonce. Static files and
// the health check bypass Session.
func NewRouter(d RouterDeps) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /static/{name}", staticHandler(d.Errors))
	mux.HandleFunc("GET /healthz", d.Health)
	for _, m := range d.Modules {
		m.Register(mux)
	}
	mux.HandleFunc("/", d.Errors.NotFound)

	var h http.Handler = mux
	if d.Session != nil {
		h = exceptPublic(d.Session(h), h)
	}
	h = middleware.CrossOrigin(h)
	h = middleware.Recover(d.Logger, d.Errors)(h)
	h = middleware.SecurityHeaders(h)
	h = middleware.Logger(d.Logger)(h)
	h = middleware.RequestID(h)
	return h
}

// exceptPublic sends static files and the health check to public, past session:
// their responses may be cached, so they must never rotate a token or set a
// cookie. Every other response depends on the cookies, so it must not be stored.
func exceptPublic(session, public http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || strings.HasPrefix(r.URL.Path, "/static/") {
			public.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		session.ServeHTTP(w, r)
	})
}

// staticHandler serves embedded assets. URLs carry a content hash (see
// static.URL), so a year-long immutable cache is safe.
func staticHandler(errs *httperr.Renderer) http.HandlerFunc {
	assets := static.FS()
	return func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		if !fs.ValidPath(name) {
			errs.NotFound(w, r)
			return
		}
		if _, err := fs.Stat(assets, name); err != nil {
			errs.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		// name is a single path segment checked with fs.ValidPath and fs.Stat against the embedded FS only.
		http.ServeFileFS(w, r, assets, name) //nolint:gosec // see comment above: the FS is embedded and read-only
	}
}
