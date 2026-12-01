// Package ratelimit implements a fixed-window rate limiter stored in Postgres,
// so every serverless instance shares the same counters.
package ratelimit

import (
	"context"
	"fmt"
	"time"

	"github.com/s09z/go-members-blog/internal/infrastructure/clock"
	"github.com/s09z/go-members-blog/internal/infrastructure/db"
	"github.com/s09z/go-members-blog/internal/infrastructure/db/sqlc"
)

// Limiter counts hits per key per fixed time window.
type Limiter struct {
	tx    *db.TxManager
	clock clock.Clock
}

// NewPostgres returns a Postgres-backed Limiter.
func NewPostgres(tx *db.TxManager, c clock.Clock) *Limiter {
	return &Limiter{tx: tx, clock: c}
}

// Allow records one hit for key and reports whether it is within limit for the
// current window. The hit is committed immediately and independently of any
// transaction in ctx: a sign-in use case that rolls back on a wrong password
// must not also roll back the attempt count, and the counter row must not stay
// locked for the caller's whole transaction. On a database error the caller
// decides fail-open or closed.
func (l *Limiter) Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, error) {
	start := l.clock.Now().Truncate(window)
	count, err := l.tx.QAutocommit().IncrementRateLimit(ctx, sqlc.IncrementRateLimitParams{Key: key, WindowStart: start})
	if err != nil {
		return false, fmt.Errorf("increment rate limit %q: %w", key, err)
	}
	return int(count) <= limit, nil
}

// Cleanup deletes windows that started before the given time.
func (l *Limiter) Cleanup(ctx context.Context, before time.Time) error {
	if err := l.tx.QAutocommit().DeleteRateLimitsBefore(ctx, before); err != nil {
		return fmt.Errorf("delete old rate limits: %w", err)
	}
	return nil
}
