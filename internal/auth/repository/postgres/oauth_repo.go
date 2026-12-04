package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/s09z/go-members-blog/internal/auth/domain"
	"github.com/s09z/go-members-blog/internal/infrastructure/db"
	"github.com/s09z/go-members-blog/internal/infrastructure/db/sqlc"
)

// OAuthAccountRepo is the PostgreSQL implementation of the OAuth account
// repository.
type OAuthAccountRepo struct {
	tx *db.TxManager
}

// NewOAuthAccountRepo returns an OAuthAccountRepo that runs on tx's pool or
// transaction.
func NewOAuthAccountRepo(tx *db.TxManager) *OAuthAccountRepo { return &OAuthAccountRepo{tx: tx} }

// MemberID returns the member linked to a provider account, or
// domain.ErrOAuthAccountNotFound.
func (r *OAuthAccountRepo) MemberID(ctx context.Context, provider, providerUserID string) (uuid.UUID, error) {
	id, err := r.tx.Q(ctx).GetMemberIDByOAuthAccount(ctx, sqlc.GetMemberIDByOAuthAccountParams{
		Provider:       provider,
		ProviderUserID: providerUserID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, domain.ErrOAuthAccountNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("select oauth account: %w", err)
	}
	return id.Bytes, nil
}

// Create links a provider account to a member. It fails if the provider account
// is already linked.
func (r *OAuthAccountRepo) Create(ctx context.Context, memberID uuid.UUID, provider, providerUserID string) error {
	err := r.tx.Q(ctx).CreateOAuthAccount(ctx, sqlc.CreateOAuthAccountParams{
		MemberID:       pgtype.UUID{Bytes: memberID, Valid: true},
		Provider:       provider,
		ProviderUserID: providerUserID,
	})
	if err != nil {
		return fmt.Errorf("insert oauth account: %w", err)
	}
	return nil
}
