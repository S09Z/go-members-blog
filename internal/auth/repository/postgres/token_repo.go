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

// TokenRepo is the PostgreSQL implementation of the email token repository.
type TokenRepo struct {
	tx *db.TxManager
}

// NewTokenRepo returns a TokenRepo that runs on tx's pool or transaction.
func NewTokenRepo(tx *db.TxManager) *TokenRepo { return &TokenRepo{tx: tx} }

// Create stores a token under its hash.
func (r *TokenRepo) Create(ctx context.Context, t domain.EmailToken) error {
	memberID, err := uuid.Parse(t.MemberID)
	if err != nil {
		return fmt.Errorf("parse member id: %w", err)
	}
	err = r.tx.Q(ctx).CreateEmailToken(ctx, sqlc.CreateEmailTokenParams{
		TokenHash: t.TokenHash,
		MemberID:  pgtype.UUID{Bytes: memberID, Valid: true},
		Purpose:   string(t.Purpose),
		ExpiresAt: t.ExpiresAt,
	})
	if err != nil {
		return fmt.Errorf("insert email token: %w", err)
	}
	return nil
}

// ByHash returns the token with this purpose that is unused and unexpired at
// now. Unknown, wrong-purpose, used and expired tokens all give
// domain.ErrTokenInvalid, so callers cannot tell them apart.
func (r *TokenRepo) ByHash(ctx context.Context, hash []byte, purpose domain.Purpose, now time.Time) (domain.EmailToken, error) {
	row, err := r.tx.Q(ctx).GetEmailTokenByHash(ctx, sqlc.GetEmailTokenByHashParams{
		TokenHash: hash,
		Purpose:   string(purpose),
		Now:       now,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.EmailToken{}, domain.ErrTokenInvalid
	}
	if err != nil {
		return domain.EmailToken{}, fmt.Errorf("select email token: %w", err)
	}
	t := domain.EmailToken{
		TokenHash: row.TokenHash,
		MemberID:  uuid.UUID(row.MemberID.Bytes).String(),
		Purpose:   domain.Purpose(row.Purpose),
		ExpiresAt: row.ExpiresAt,
	}
	if row.UsedAt.Valid {
		at := row.UsedAt.Time
		t.UsedAt = &at
	}
	return t, nil
}

// MarkUsed consumes a token once. It returns domain.ErrTokenUsed when the
// token was already consumed (or does not exist).
func (r *TokenRepo) MarkUsed(ctx context.Context, hash []byte, at time.Time) error {
	n, err := r.tx.Q(ctx).MarkEmailTokenUsed(ctx, sqlc.MarkEmailTokenUsedParams{
		UsedAt:    pgtype.Timestamptz{Time: at, Valid: true},
		TokenHash: hash,
	})
	if err != nil {
		return fmt.Errorf("mark email token used: %w", err)
	}
	if n == 0 {
		return domain.ErrTokenUsed
	}
	return nil
}

// DeleteForMember removes a member's tokens of one purpose.
func (r *TokenRepo) DeleteForMember(ctx context.Context, memberID uuid.UUID, purpose domain.Purpose) error {
	err := r.tx.Q(ctx).DeleteEmailTokensForMember(ctx, sqlc.DeleteEmailTokensForMemberParams{
		MemberID: pgtype.UUID{Bytes: memberID, Valid: true},
		Purpose:  string(purpose),
	})
	if err != nil {
		return fmt.Errorf("delete member email tokens: %w", err)
	}
	return nil
}
