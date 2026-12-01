package middleware

import (
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/s09z/go-members-blog/internal/delivery/http/httperr"
)

// Recover turns a handler panic into a 500 page. The stack goes to the log,
// never to the response.
func Recover(l *slog.Logger, errs *httperr.Renderer) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				p := recover()
				if p == nil {
					return
				}
				if p == http.ErrAbortHandler { //nolint:errorlint // sentinel panic value, compared by identity per net/http docs
					panic(p)
				}
				l.Error("panic in handler",
					"request_id", RequestIDFrom(r.Context()), "path", r.URL.Path,
					"panic", p, "stack", string(debug.Stack()))
				errs.Render(w, r, errors.New("handler panic"))
			}()
			next.ServeHTTP(w, r)
		})
	}
}
