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

// RefreshRepo is the PostgreSQL implementation of the refresh token repository.
type RefreshRepo struct {
	tx *db.TxManager
}

// NewRefreshRepo returns a RefreshRepo that runs on tx's pool or transaction.
func NewRefreshRepo(tx *db.TxManager) *RefreshRepo { return &RefreshRepo{tx: tx} }

// Create stores an unused refresh token under its hash.
func (r *RefreshRepo) Create(ctx context.Context, t domain.RefreshToken) error {
	familyID, err := uuid.Parse(t.FamilyID)
	if err != nil {
		return fmt.Errorf("parse family id: %w", err)
	}
	memberID, err := uuid.Parse(t.MemberID)
	if err != nil {
		return fmt.Errorf("parse member id: %w", err)
	}
	err = r.tx.Q(ctx).CreateRefreshToken(ctx, sqlc.CreateRefreshTokenParams{
		TokenHash: t.TokenHash,
		FamilyID:  pgtype.UUID{Bytes: familyID, Valid: true},
		MemberID:  pgtype.UUID{Bytes: memberID, Valid: true},
		ExpiresAt: t.ExpiresAt,
		CreatedAt: t.CreatedAt,
	})
	if err != nil {
		return fmt.Errorf("insert refresh token: %w", err)
	}
	return nil
}

// ByHash returns the token whether or not it is used or expired, or
// domain.ErrSessionNotFound.
func (r *RefreshRepo) ByHash(ctx context.Context, hash []byte) (domain.RefreshToken, error) {
	row, err := r.tx.Q(ctx).GetRefreshTokenByHash(ctx, hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.RefreshToken{}, domain.ErrSessionNotFound
	}
	if err != nil {
		return domain.RefreshToken{}, fmt.Errorf("select refresh token: %w", err)
	}
	t := domain.RefreshToken{
		TokenHash: row.TokenHash,
		FamilyID:  uuid.UUID(row.FamilyID.Bytes).String(),
		MemberID:  uuid.UUID(row.MemberID.Bytes).String(),
		ExpiresAt: row.ExpiresAt,
		CreatedAt: row.CreatedAt,
	}
	if row.UsedAt.Valid {
		at := row.UsedAt.Time
		t.UsedAt = &at
	}
	t.SuccessorHash = row.SuccessorHash
	if row.SupersededAt.Valid {
		at := row.SupersededAt.Time
		t.SupersededAt = &at
	}
	return t, nil
}

// MarkUsed records the first use of a token that is unused and unexpired at at.
// Any other token gives domain.ErrSessionNotFound, so only one caller can win.
func (r *RefreshRepo) MarkUsed(ctx context.Context, hash []byte, at time.Time) error {
	_, err := r.tx.Q(ctx).MarkRefreshTokenUsed(ctx, sqlc.MarkRefreshTokenUsedParams{
		UsedAt:    pgtype.Timestamptz{Time: at, Valid: true},
		TokenHash: hash,
		Now:       at,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrSessionNotFound
	}
	if err != nil {
		return fmt.Errorf("mark refresh token used: %w", err)
	}
	return nil
}

// SetSuccessor records the token that replaced a used one and moves its time of
// use to at. An unused, superseded or unknown token gives
// domain.ErrSessionNotFound.
func (r *RefreshRepo) SetSuccessor(ctx context.Context, hash, successor []byte, at time.Time) error {
	_, err := r.tx.Q(ctx).SetRefreshTokenSuccessor(ctx, sqlc.SetRefreshTokenSuccessorParams{
		SuccessorHash: successor,
		UsedAt:        pgtype.Timestamptz{Time: at, Valid: true},
		TokenHash:     hash,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrSessionNotFound
	}
	if err != nil {
		return fmt.Errorf("set refresh token successor: %w", err)
	}
	return nil
}

// Supersede marks an unused token as replaced without having been presented. A
// used, superseded or unknown token gives domain.ErrSessionNotFound.
func (r *RefreshRepo) Supersede(ctx context.Context, hash []byte, at time.Time) error {
	_, err := r.tx.Q(ctx).SupersedeRefreshToken(ctx, sqlc.SupersedeRefreshTokenParams{
		SupersededAt: pgtype.Timestamptz{Time: at, Valid: true},
		TokenHash:    hash,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrSessionNotFound
	}
	if err != nil {
		return fmt.Errorf("supersede refresh token: %w", err)
	}
	return nil
}

// DeleteFamily removes every refresh token of a family.
func (r *RefreshRepo) DeleteFamily(ctx context.Context, familyID uuid.UUID) error {
	if err := r.tx.Q(ctx).DeleteRefreshFamily(ctx, pgtype.UUID{Bytes: familyID, Valid: true}); err != nil {
		return fmt.Errorf("delete refresh family: %w", err)
	}
	return nil
}

// DeleteAllForMember removes every refresh token of a member.
func (r *RefreshRepo) DeleteAllForMember(ctx context.Context, memberID uuid.UUID) error {
	err := r.tx.Q(ctx).DeleteRefreshTokensForMember(ctx, pgtype.UUID{Bytes: memberID, Valid: true})
	if err != nil {
		return fmt.Errorf("delete member refresh tokens: %w", err)
	}
	return nil
}
