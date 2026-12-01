// Package postgres stores sessions and email tokens in PostgreSQL through sqlc.
// Only SHA-256 hashes ever reach this package; raw tokens never do.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/s09z/go-members-blog/internal/auth/domain"
	"github.com/s09z/go-members-blog/internal/infrastructure/db"
	"github.com/s09z/go-members-blog/internal/infrastructure/db/sqlc"
)

// SessionRepo is the PostgreSQL implementation of the session repository.
type SessionRepo struct {
	tx *db.TxManager
}

// NewSessionRepo returns a SessionRepo that runs on tx's pool or transaction.
func NewSessionRepo(tx *db.TxManager) *SessionRepo { return &SessionRepo{tx: tx} }

// Create stores a session under the hash of its cookie value.
func (r *SessionRepo) Create(ctx context.Context, tokenHash []byte, memberID uuid.UUID, createdAt, expiresAt time.Time) error {
	err := r.tx.Q(ctx).CreateSession(ctx, sqlc.CreateSessionParams{
		TokenHash: tokenHash,
		MemberID:  pgtype.UUID{Bytes: memberID, Valid: true},
		ExpiresAt: expiresAt,
		CreatedAt: createdAt,
	})
	if err != nil {
		return fmt.Errorf("insert session: %w", err)
	}
	return nil
}

// ByHash returns the session that is still live at now, or
// domain.ErrSessionNotFound for an unknown or expired one.
func (r *SessionRepo) ByHash(ctx context.Context, hash []byte, now time.Time) (domain.Session, error) {
	row, err := r.tx.Q(ctx).GetSessionByHash(ctx, sqlc.GetSessionByHashParams{TokenHash: hash, Now: now})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Session{}, domain.ErrSessionNotFound
	}
	if err != nil {
		return domain.Session{}, fmt.Errorf("select session: %w", err)
	}
	return domain.Session{
		TokenHash: row.TokenHash,
		MemberID:  uuid.UUID(row.MemberID.Bytes).String(),
		ExpiresAt: row.ExpiresAt,
		CreatedAt: row.CreatedAt,
	}, nil
}

// Extend moves a session's expiry.
func (r *SessionRepo) Extend(ctx context.Context, hash []byte, expiresAt time.Time) error {
	err := r.tx.Q(ctx).TouchSession(ctx, sqlc.TouchSessionParams{ExpiresAt: expiresAt, TokenHash: hash})
	if err != nil {
		return fmt.Errorf("extend session: %w", err)
	}
	return nil
}

// Delete removes one session.
func (r *SessionRepo) Delete(ctx context.Context, hash []byte) error {
	if err := r.tx.Q(ctx).DeleteSession(ctx, hash); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

// DeleteAllForMember removes every session of a member.
func (r *SessionRepo) DeleteAllForMember(ctx context.Context, memberID uuid.UUID) error {
	err := r.tx.Q(ctx).DeleteSessionsForMember(ctx, pgtype.UUID{Bytes: memberID, Valid: true})
	if err != nil {
		return fmt.Errorf("delete member sessions: %w", err)
	}
	return nil
}
