package postgres

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/s09z/go-members-blog/internal/infrastructure/db"
	"github.com/s09z/go-members-blog/internal/member/domain"
)

func newMember(email string) domain.Member {
	return domain.Member{ID: uuid.NewString(), Email: email, Name: "Alice", PasswordHash: "hash-1"}
}

func TestMemberRepo_CreateAndLookup(t *testing.T) {
	ctx := context.Background()
	repo := NewMemberRepo(db.NewTxManager(db.NewTestDB(t)))
	m := newMember("alice@example.com")
	if err := repo.Create(ctx, m); err != nil {
		t.Fatalf("Create: %v", err)
	}

	tests := []struct {
		name   string
		lookup func() (domain.Member, error)
	}{
		{"by email, different case", func() (domain.Member, error) { return repo.ByEmail(ctx, "ALICE@example.com") }},
		{"by id", func() (domain.Member, error) { return repo.ByID(ctx, uuid.MustParse(m.ID)) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.lookup()
			if err != nil {
				t.Fatalf("lookup: %v", err)
			}
			if got.ID != m.ID || got.Email != m.Email || got.Name != m.Name || got.PasswordHash != m.PasswordHash {
				t.Fatalf("got %+v, want %+v", got, m)
			}
			if got.EmailVerifiedAt != nil || got.Tier != domain.TierFree || got.CreatedAt.IsZero() {
				t.Fatalf("unexpected defaults: %+v", got)
			}
		})
	}
}

func TestMemberRepo_NotFound(t *testing.T) {
	ctx := context.Background()
	repo := NewMemberRepo(db.NewTxManager(db.NewTestDB(t)))
	if _, err := repo.ByEmail(ctx, "nobody@example.com"); !errors.Is(err, domain.ErrMemberNotFound) {
		t.Fatalf("ByEmail err = %v, want ErrMemberNotFound", err)
	}
	if _, err := repo.ByID(ctx, uuid.New()); !errors.Is(err, domain.ErrMemberNotFound) {
		t.Fatalf("ByID err = %v, want ErrMemberNotFound", err)
	}
}

func TestMemberRepo_UniqueEmailRace(t *testing.T) {
	ctx := context.Background()
	repo := NewMemberRepo(db.NewTxManager(db.NewTestDB(t)))

	const n = 10
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = repo.Create(ctx, newMember("same@example.com"))
		}()
	}
	wg.Wait()

	var ok, taken int
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, domain.ErrEmailTaken):
			taken++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if ok != 1 || taken != n-1 {
		t.Fatalf("ok=%d taken=%d, want 1 and %d", ok, taken, n-1)
	}
}

func TestMemberRepo_UniqueEmailIgnoresCase(t *testing.T) {
	ctx := context.Background()
	repo := NewMemberRepo(db.NewTxManager(db.NewTestDB(t)))
	if err := repo.Create(ctx, newMember("alice@example.com")); err != nil {
		t.Fatalf("first Create: %v", err)
	}
	if err := repo.Create(ctx, newMember("Alice@Example.com")); !errors.Is(err, domain.ErrEmailTaken) {
		t.Fatalf("second Create err = %v, want ErrEmailTaken", err)
	}
}

func TestMemberRepo_MarkVerifiedAndSetPasswordHash(t *testing.T) {
	ctx := context.Background()
	repo := NewMemberRepo(db.NewTxManager(db.NewTestDB(t)))
	m := newMember("alice@example.com")
	if err := repo.Create(ctx, m); err != nil {
		t.Fatalf("Create: %v", err)
	}
	id := uuid.MustParse(m.ID)

	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	if err := repo.MarkVerified(ctx, id, at); err != nil {
		t.Fatalf("MarkVerified: %v", err)
	}
	// A second call must not move the original verification time.
	if err := repo.MarkVerified(ctx, id, at.Add(time.Hour)); err != nil {
		t.Fatalf("MarkVerified again: %v", err)
	}
	if err := repo.SetPasswordHash(ctx, id, "hash-2"); err != nil {
		t.Fatalf("SetPasswordHash: %v", err)
	}

	got, err := repo.ByID(ctx, id)
	if err != nil {
		t.Fatalf("ByID: %v", err)
	}
	if got.EmailVerifiedAt == nil || !got.EmailVerifiedAt.Equal(at) {
		t.Fatalf("EmailVerifiedAt = %v, want %v", got.EmailVerifiedAt, at)
	}
	if got.PasswordHash != "hash-2" {
		t.Fatalf("PasswordHash = %q, want hash-2", got.PasswordHash)
	}
}
