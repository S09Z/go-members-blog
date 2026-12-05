package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/s09z/go-members-blog/internal/auth/domain"
	"github.com/s09z/go-members-blog/internal/infrastructure/db"
)

func TestOAuthAccountRepo_CreateAndMemberID(t *testing.T) {
	ctx := context.Background()
	pool := db.NewTestDB(t)
	repo := NewOAuthAccountRepo(db.NewTxManager(pool))
	alice, bob := seedMember(t, pool), seedMember(t, pool)

	if err := repo.Create(ctx, alice, "github", "12345"); err != nil {
		t.Fatalf("Create: %v", err)
	}
	got, err := repo.MemberID(ctx, "github", "12345")
	if err != nil || got != alice {
		t.Fatalf("MemberID = %v, %v; want %v", got, err, alice)
	}

	// The link is keyed by provider and id together.
	for _, key := range [][2]string{{"google", "12345"}, {"github", "54321"}} {
		if _, err := repo.MemberID(ctx, key[0], key[1]); !errors.Is(err, domain.ErrOAuthAccountNotFound) {
			t.Fatalf("MemberID(%s, %s) err = %v, want ErrOAuthAccountNotFound", key[0], key[1], err)
		}
	}

	// One provider account can never be moved or shared.
	if err := repo.Create(ctx, bob, "github", "12345"); err == nil {
		t.Fatal("second Create for the same provider account succeeded")
	}
	if got, err := repo.MemberID(ctx, "github", "12345"); err != nil || got != alice {
		t.Fatalf("after duplicate: MemberID = %v, %v; want %v", got, err, alice)
	}
}

func TestOAuthAccountRepo_JoinsTransaction(t *testing.T) {
	ctx := context.Background()
	pool := db.NewTestDB(t)
	tx := db.NewTxManager(pool)
	repo := NewOAuthAccountRepo(tx)
	memberID := seedMember(t, pool)
	rollback := errors.New("roll back")

	err := tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := repo.Create(ctx, memberID, "github", "12345"); err != nil {
			return err
		}
		if got, err := repo.MemberID(ctx, "github", "12345"); err != nil || got != memberID {
			t.Errorf("inside tx: MemberID = %v, %v", got, err)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatalf("WithinTx err = %v", err)
	}
	if _, err := repo.MemberID(ctx, "github", "12345"); !errors.Is(err, domain.ErrOAuthAccountNotFound) {
		t.Fatalf("after rollback err = %v, want ErrOAuthAccountNotFound", err)
	}
}
