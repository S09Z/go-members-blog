// Package postgres stores members in PostgreSQL through sqlc.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/s09z/go-members-blog/internal/infrastructure/db"
	"github.com/s09z/go-members-blog/internal/infrastructure/db/sqlc"
	"github.com/s09z/go-members-blog/internal/member/domain"
)

const uniqueViolation = "23505"

// MemberRepo is the PostgreSQL implementation of the member repository.
type MemberRepo struct {
	tx *db.TxManager
}

// NewMemberRepo returns a MemberRepo that runs on tx's pool or transaction.
func NewMemberRepo(tx *db.TxManager) *MemberRepo { return &MemberRepo{tx: tx} }

// Create inserts m. It returns domain.ErrEmailTaken when the email (compared
// case-insensitively) is already registered.
func (r *MemberRepo) Create(ctx context.Context, m domain.Member) error {
	id, err := uuid.Parse(m.ID)
	if err != nil {
		return fmt.Errorf("parse member id: %w", err)
	}
	_, err = r.tx.Q(ctx).CreateMember(ctx, sqlc.CreateMemberParams{
		ID:           pgtype.UUID{Bytes: id, Valid: true},
		Email:        m.Email,
		PasswordHash: pgtype.Text{String: m.PasswordHash, Valid: m.PasswordHash != ""},
		Name:         pgtype.Text{String: m.Name, Valid: m.Name != ""},
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
		return domain.ErrEmailTaken
	}
	if err != nil {
		return fmt.Errorf("insert member: %w", err)
	}
	return nil
}

// ByEmail finds a member by email, ignoring case.
func (r *MemberRepo) ByEmail(ctx context.Context, email string) (domain.Member, error) {
	row, err := r.tx.Q(ctx).GetMemberByEmail(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Member{}, domain.ErrMemberNotFound
	}
	if err != nil {
		return domain.Member{}, fmt.Errorf("select member by email: %w", err)
	}
	return toMember(row), nil
}

// ByID finds a member by id.
func (r *MemberRepo) ByID(ctx context.Context, id uuid.UUID) (domain.Member, error) {
	row, err := r.tx.Q(ctx).GetMemberByID(ctx, pgtype.UUID{Bytes: id, Valid: true})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Member{}, domain.ErrMemberNotFound
	}
	if err != nil {
		return domain.Member{}, fmt.Errorf("select member by id: %w", err)
	}
	return toMember(row), nil
}

// MarkVerified records that the member proved ownership of their email. A
// member that is already verified keeps the original time.
func (r *MemberRepo) MarkVerified(ctx context.Context, id uuid.UUID, at time.Time) error {
	err := r.tx.Q(ctx).SetEmailVerified(ctx, sqlc.SetEmailVerifiedParams{
		VerifiedAt: pgtype.Timestamptz{Time: at, Valid: true},
		ID:         pgtype.UUID{Bytes: id, Valid: true},
	})
	if err != nil {
		return fmt.Errorf("mark member verified: %w", err)
	}
	return nil
}

// SetPasswordHash replaces the member's password hash.
func (r *MemberRepo) SetPasswordHash(ctx context.Context, id uuid.UUID, hash string) error {
	err := r.tx.Q(ctx).UpdatePasswordHash(ctx, sqlc.UpdatePasswordHashParams{
		PasswordHash: pgtype.Text{String: hash, Valid: true},
		ID:           pgtype.UUID{Bytes: id, Valid: true},
	})
	if err != nil {
		return fmt.Errorf("update password hash: %w", err)
	}
	return nil
}

// Lock holds the member's row until the surrounding transaction ends, so that
// transactions locking the same member run one after another. An unknown id
// locks nothing.
func (r *MemberRepo) Lock(ctx context.Context, id uuid.UUID) error {
	if err := r.tx.Q(ctx).LockMember(ctx, pgtype.UUID{Bytes: id, Valid: true}); err != nil {
		return fmt.Errorf("lock member: %w", err)
	}
	return nil
}

// toMember maps a row to the domain entity. Every member is on the free tier
// until billing (Plan 4) adds a tier column.
func toMember(row sqlc.Member) domain.Member {
	m := domain.Member{
		ID:           uuid.UUID(row.ID.Bytes).String(),
		Email:        row.Email,
		Name:         row.Name.String,
		PasswordHash: row.PasswordHash.String,
		Tier:         domain.TierFree,
		CreatedAt:    row.CreatedAt,
	}
	if row.EmailVerifiedAt.Valid {
		at := row.EmailVerifiedAt.Time
		m.EmailVerifiedAt = &at
	}
	return m
}
