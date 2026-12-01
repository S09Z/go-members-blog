package ratelimit_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/s09z/go-members-blog/internal/infrastructure/clock"
	"github.com/s09z/go-members-blog/internal/infrastructure/db"
	"github.com/s09z/go-members-blog/internal/infrastructure/ratelimit"
)

var t0 = time.Date(2026, 12, 1, 10, 0, 30, 0, time.UTC)

func newLimiter(t *testing.T) (*ratelimit.Limiter, *clock.Fixed, func() int) {
	t.Helper()
	pool := db.NewTestDB(t)
	clk := &clock.Fixed{T: t0}
	l := ratelimit.NewPostgres(db.NewTxManager(pool), clk)
	rows := func() int {
		var n int
		if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM rate_limits`).Scan(&n); err != nil {
			t.Fatalf("count rows: %v", err)
		}
		return n
	}
	return l, clk, rows
}

func TestAllow_BlocksAfterLimit(t *testing.T) {
	l, _, _ := newLimiter(t)
	want := []bool{true, true, true, false, false}
	for i, w := range want {
		got, err := l.Allow(context.Background(), "signin:1.1.1.1", 3, time.Minute)
		if err != nil {
			t.Fatalf("Allow #%d: %v", i+1, err)
		}
		if got != w {
			t.Fatalf("Allow #%d = %v, want %v", i+1, got, w)
		}
	}
}

func TestAllow_NewWindowResets(t *testing.T) {
	l, clk, _ := newLimiter(t)
	for i := 0; i < 4; i++ {
		_, _ = l.Allow(context.Background(), "k", 3, time.Minute)
	}
	clk.T = t0.Add(61 * time.Second)
	got, err := l.Allow(context.Background(), "k", 3, time.Minute)
	if err != nil {
		t.Fatalf("Allow: %v", err)
	}
	if !got {
		t.Fatal("a new window must start with a fresh count")
	}
}

func TestAllow_KeysIndependent(t *testing.T) {
	l, _, _ := newLimiter(t)
	for i := 0; i < 4; i++ {
		_, _ = l.Allow(context.Background(), "signin:1.1.1.1", 3, time.Minute)
	}
	got, err := l.Allow(context.Background(), "signin:2.2.2.2", 3, time.Minute)
	if err != nil {
		t.Fatalf("Allow: %v", err)
	}
	if !got {
		t.Fatal("another key must not be affected")
	}
}

func TestCleanup_RemovesOldWindows(t *testing.T) {
	l, clk, rows := newLimiter(t)
	ctx := context.Background()
	_, _ = l.Allow(ctx, "k", 3, time.Minute) // window 10:00
	clk.T = t0.Add(2 * time.Minute)
	_, _ = l.Allow(ctx, "k", 3, time.Minute) // window 10:02

	if err := l.Cleanup(ctx, t0.Add(time.Minute)); err != nil {
		t.Fatalf("Cleanup: %v", err)
	}
	if n := rows(); n != 1 {
		t.Fatalf("rows after cleanup = %d, want 1", n)
	}
}

// A sign-in use case may run inside a transaction that rolls back on a wrong
// password. The attempt must still count, or guessing would be unlimited.
func TestAllow_CountsEvenWhenCallersTransactionRollsBack(t *testing.T) {
	pool := db.NewTestDB(t)
	tm := db.NewTxManager(pool)
	l := ratelimit.NewPostgres(tm, &clock.Fixed{T: t0})
	ctx := context.Background()

	for i := 0; i < 5; i++ {
		_ = tm.WithinTx(ctx, func(ctx context.Context) error {
			if _, err := l.Allow(ctx, "signin", 3, time.Minute); err != nil {
				return err
			}
			return errors.New("wrong password") // forces rollback
		})
	}
	allowed, err := l.Allow(ctx, "signin", 3, time.Minute)
	if err != nil {
		t.Fatalf("Allow: %v", err)
	}
	if allowed {
		t.Fatal("5 failed attempts rolled back must still exhaust a limit of 3")
	}
}
