package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"time"
)

// Limiter is the part of the Postgres rate limiter the middleware needs.
type Limiter interface {
	Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, error)
}

// Rule is one rate-limit rule. KeyFunc returns the per-request subject (an IP
// or a hashed email); the bucket key is Name + ":" + subject so rules never
// share a bucket.
type Rule struct {
	Name    string
	Limit   int
	Window  time.Duration
	KeyFunc func(*http.Request) string
}

// RateLimit answers 429 with Retry-After once a rule's limit is exceeded. A
// limiter failure is a 500: auth routes fail closed.
func RateLimit(l Limiter, rule Rule) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ok, err := l.Allow(r.Context(), rule.Name+":"+rule.KeyFunc(r), rule.Limit, rule.Window)
			if err != nil {
				slog.ErrorContext(r.Context(), "rate limit", "rule", rule.Name, "err", err)
				http.Error(w, "internal server error", http.StatusInternalServerError)
				return
			}
			if !ok {
				w.Header().Set("Retry-After", strconv.Itoa(int(rule.Window.Seconds())))
				http.Error(w, "too many requests", http.StatusTooManyRequests)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
