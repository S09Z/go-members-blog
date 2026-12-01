package middleware_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/s09z/go-members-blog/internal/delivery/http/middleware"
)

// countLimiter allows `limit` calls per key, like the real limiter.
type countLimiter struct {
	counts map[string]int
	err    error
}

func (c *countLimiter) Allow(_ context.Context, key string, limit int, _ time.Duration) (bool, error) {
	if c.err != nil {
		return false, c.err
	}
	c.counts[key]++
	return c.counts[key] <= limit, nil
}

func newLimiter() *countLimiter { return &countLimiter{counts: map[string]int{}} }

func limited(l middleware.Limiter, rule middleware.Rule) http.Handler {
	return middleware.RateLimit(l, rule)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
}

func do(h http.Handler) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/signin", nil))
	return rec
}

func TestRateLimit_Returns429WithRetryAfter(t *testing.T) {
	h := limited(newLimiter(), middleware.Rule{
		Name: "signin-ip", Limit: 10, Window: 15 * time.Minute,
		KeyFunc: func(*http.Request) string { return "1.2.3.4" },
	})
	for i := 1; i <= 10; i++ {
		if rec := do(h); rec.Code != http.StatusNoContent {
			t.Fatalf("attempt %d: code %d, want 204", i, rec.Code)
		}
	}
	rec := do(h)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("11th attempt: code %d, want 429", rec.Code)
	}
	if got := rec.Header().Get("Retry-After"); got != "900" {
		t.Fatalf("Retry-After = %q, want 900", got)
	}
}

func TestRateLimit_RulesDoNotShareBuckets(t *testing.T) {
	l := newLimiter()
	key := func(*http.Request) string { return "same" }
	a := limited(l, middleware.Rule{Name: "a", Limit: 1, Window: time.Hour, KeyFunc: key})
	b := limited(l, middleware.Rule{Name: "b", Limit: 1, Window: time.Hour, KeyFunc: key})
	if do(a).Code != http.StatusNoContent || do(b).Code != http.StatusNoContent {
		t.Fatal("rules a and b share a bucket")
	}
}

func TestRateLimit_LimiterErrorFailsClosed(t *testing.T) {
	l := newLimiter()
	l.err = errors.New("db down")
	h := limited(l, middleware.Rule{Name: "x", Limit: 1, Window: time.Hour, KeyFunc: func(*http.Request) string { return "k" }})
	if rec := do(h); rec.Code != http.StatusInternalServerError {
		t.Fatalf("code %d, want 500", rec.Code)
	}
}
