package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/s09z/go-members-blog/internal/infrastructure/db/sqlc"
)

type txKey struct{}

// TxManager runs use-case work inside a database transaction. Use cases open
// transactions through it; handlers and repositories never do.
type TxManager struct {
	pool *pgxpool.Pool
}

// NewTxManager returns a TxManager backed by pool.
func NewTxManager(pool *pgxpool.Pool) *TxManager { return &TxManager{pool: pool} }

// WithinTx runs fn in a transaction: commit on nil, rollback on error or
// panic (the panic is re-raised). A nested call joins the outer transaction.
func (m *TxManager) WithinTx(ctx context.Context, fn func(ctx context.Context) error) (err error) {
	if _, ok := ctx.Value(txKey{}).(pgx.Tx); ok {
		return fn(ctx)
	}
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	// Roll back even if ctx is already cancelled.
	rollback := func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }
	defer func() {
		if p := recover(); p != nil {
			rollback()
			panic(p)
		}
	}()

	if err := fn(context.WithValue(ctx, txKey{}, tx)); err != nil {
		rollback()
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}

// Q returns queries bound to the transaction carried by ctx, or to the pool
// when there is none.
func (m *TxManager) Q(ctx context.Context) *sqlc.Queries {
	if tx, ok := ctx.Value(txKey{}).(pgx.Tx); ok {
		return sqlc.New(tx)
	}
	return sqlc.New(m.pool)
}

// QAutocommit returns queries bound to the pool, ignoring any transaction in
// the context. Use it for work that must survive the caller's rollback, such
// as rate-limit counters.
func (m *TxManager) QAutocommit() *sqlc.Queries { return sqlc.New(m.pool) }
