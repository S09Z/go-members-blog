package db

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/s09z/go-member-blog-app/internal/infrastructure/db/sqlc"
)

func tableExists(t *testing.T, pool *pgxpool.Pool, name string) bool {
	t.Helper()
	var exists bool
	err := pool.QueryRow(context.Background(), `SELECT to_regclass($1) IS NOT NULL`, name).Scan(&exists)
	if err != nil {
		t.Fatalf("to_regclass: %v", err)
	}
	return exists
}

func rowCount(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM rate_limits`).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	return n
}

func insertRow(ctx context.Context, tm *TxManager) error {
	_, err := tm.Q(ctx).IncrementRateLimit(ctx, sqlc.IncrementRateLimitParams{
		Key:         "k",
		WindowStart: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	})
	return err
}

func TestMigrate_CreatesRateLimits(t *testing.T) {
	pool := newSchema(t)
	if tableExists(t, pool, "rate_limits") {
		t.Fatal("fresh schema must not have rate_limits yet")
	}
	if err := Migrate(context.Background(), pool); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if !tableExists(t, pool, "rate_limits") {
		t.Fatal("rate_limits missing after Migrate")
	}
}

func TestMigrate_Idempotent(t *testing.T) {
	pool := newSchema(t)
	for i := 0; i < 2; i++ {
		if err := Migrate(context.Background(), pool); err != nil {
			t.Fatalf("Migrate call %d: %v", i+1, err)
		}
	}
}

func TestWithinTx_RollsBackOnError(t *testing.T) {
	pool := NewTestDB(t)
	tm := NewTxManager(pool)
	boom := errors.New("boom")

	err := tm.WithinTx(context.Background(), func(ctx context.Context) error {
		if err := insertRow(ctx, tm); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("WithinTx error = %v, want boom", err)
	}
	if n := rowCount(t, pool); n != 0 {
		t.Fatalf("rows after rollback = %d, want 0", n)
	}
}

func TestWithinTx_RollsBackOnPanic(t *testing.T) {
	pool := NewTestDB(t)
	tm := NewTxManager(pool)

	func() {
		defer func() {
			if recover() == nil {
				t.Error("expected the panic to propagate")
			}
		}()
		_ = tm.WithinTx(context.Background(), func(ctx context.Context) error {
			if err := insertRow(ctx, tm); err != nil {
				return err
			}
			panic("kaboom")
		})
	}()
	if n := rowCount(t, pool); n != 0 {
		t.Fatalf("rows after panic = %d, want 0", n)
	}
}

func TestWithinTx_Commits(t *testing.T) {
	pool := NewTestDB(t)
	tm := NewTxManager(pool)

	err := tm.WithinTx(context.Background(), func(ctx context.Context) error {
		return insertRow(ctx, tm)
	})
	if err != nil {
		t.Fatalf("WithinTx: %v", err)
	}
	if n := rowCount(t, pool); n != 1 {
		t.Fatalf("rows after commit = %d, want 1", n)
	}
}

func TestQ_OutsideTxUsesPool(t *testing.T) {
	pool := NewTestDB(t)
	tm := NewTxManager(pool)
	if err := insertRow(context.Background(), tm); err != nil {
		t.Fatalf("insert outside tx: %v", err)
	}
	if n := rowCount(t, pool); n != 1 {
		t.Fatalf("rows = %d, want 1 (autocommit)", n)
	}
}
