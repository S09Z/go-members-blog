package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/s09z/go-members-blog/internal/auth/domain"
	"github.com/s09z/go-members-blog/internal/infrastructure/db"
)

func newToken(raw string, memberID uuid.UUID, purpose domain.Purpose, expires time.Time) domain.EmailToken {
	return domain.EmailToken{
		TokenHash: domain.HashToken(raw),
		MemberID:  memberID.String(),
		Purpose:   purpose,
		ExpiresAt: expires,
	}
}

func TestTokenRepo_ByHash(t *testing.T) {
	ctx := context.Background()
	pool := db.NewTestDB(t)
	repo := NewTokenRepo(db.NewTxManager(pool))
	memberID := seedMember(t, pool)
	expires := now.Add(time.Hour)
	if err := repo.Create(ctx, newToken("raw", memberID, domain.PurposeVerify, expires)); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := repo.Create(ctx, newToken("used", memberID, domain.PurposeVerify, expires)); err != nil {
		t.Fatalf("Create used: %v", err)
	}
	if err := repo.MarkUsed(ctx, domain.HashToken("used"), now); err != nil {
		t.Fatalf("MarkUsed: %v", err)
	}

	tests := []struct {
		name    string
		raw     string
		purpose domain.Purpose
		at      time.Time
		wantErr error
	}{
		{"live token", "raw", domain.PurposeVerify, now, nil},
		{"wrong purpose", "raw", domain.PurposeReset, now, domain.ErrTokenInvalid},
		{"expired", "raw", domain.PurposeVerify, expires.Add(time.Second), domain.ErrTokenInvalid},
		{"already used", "used", domain.PurposeVerify, now, domain.ErrTokenInvalid},
		{"unknown", "nope", domain.PurposeVerify, now, domain.ErrTokenInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := repo.ByHash(ctx, domain.HashToken(tt.raw), tt.purpose, tt.at)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if err == nil && (got.MemberID != memberID.String() || got.Purpose != tt.purpose || got.UsedAt != nil) {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestTokenRepo_StoresHashOnly(t *testing.T) {
	ctx := context.Background()
	pool := db.NewTestDB(t)
	repo := NewTokenRepo(db.NewTxManager(pool))
	memberID := seedMember(t, pool)
	if err := repo.Create(ctx, newToken("raw", memberID, domain.PurposeReset, now.Add(time.Hour))); err != nil {
		t.Fatalf("Create: %v", err)
	}
	var stored []byte
	if err := pool.QueryRow(ctx, `SELECT token_hash FROM email_tokens`).Scan(&stored); err != nil {
		t.Fatalf("select: %v", err)
	}
	if string(stored) != string(domain.HashToken("raw")) {
		t.Fatalf("stored = %x, want sha256(raw)", stored)
	}
}

func TestTokenRepo_MarkUsedOnce(t *testing.T) {
	ctx := context.Background()
	pool := db.NewTestDB(t)
	repo := NewTokenRepo(db.NewTxManager(pool))
	memberID := seedMember(t, pool)
	hash := domain.HashToken("raw")
	if err := repo.Create(ctx, newToken("raw", memberID, domain.PurposeVerify, now.Add(time.Hour))); err != nil {
		t.Fatalf("Create: %v", err)
	}

	if err := repo.MarkUsed(ctx, hash, now); err != nil {
		t.Fatalf("first MarkUsed: %v", err)
	}
	if err := repo.MarkUsed(ctx, hash, now); !errors.Is(err, domain.ErrTokenUsed) {
		t.Fatalf("second MarkUsed err = %v, want ErrTokenUsed", err)
	}
}

func TestTokenRepo_DeleteForMember(t *testing.T) {
	ctx := context.Background()
	pool := db.NewTestDB(t)
	repo := NewTokenRepo(db.NewTxManager(pool))
	memberID := seedMember(t, pool)
	expires := now.Add(time.Hour)
	for _, tok := range []domain.EmailToken{
		newToken("v", memberID, domain.PurposeVerify, expires),
		newToken("r", memberID, domain.PurposeReset, expires),
	} {
		if err := repo.Create(ctx, tok); err != nil {
			t.Fatalf("Create: %v", err)
		}
	}

	if err := repo.DeleteForMember(ctx, memberID, domain.PurposeReset); err != nil {
		t.Fatalf("DeleteForMember: %v", err)
	}
	if _, err := repo.ByHash(ctx, domain.HashToken("r"), domain.PurposeReset, now); !errors.Is(err, domain.ErrTokenInvalid) {
		t.Fatalf("reset token survived: %v", err)
	}
	if _, err := repo.ByHash(ctx, domain.HashToken("v"), domain.PurposeVerify, now); err != nil {
		t.Fatalf("verify token was deleted: %v", err)
	}
}
