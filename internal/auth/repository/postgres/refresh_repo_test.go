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

func refreshToken(raw string, member, family uuid.UUID) domain.RefreshToken {
	return domain.RefreshToken{
		TokenHash: domain.HashToken(raw), FamilyID: family.String(), MemberID: member.String(),
		CreatedAt: now, ExpiresAt: now.Add(time.Hour),
	}
}

func TestRefreshRepo_StoresHashOnly(t *testing.T) {
	ctx := context.Background()
	pool := db.NewTestDB(t)
	repo := NewRefreshRepo(db.NewTxManager(pool))
	member, family := seedMember(t, pool), uuid.New()
	if err := repo.Create(ctx, refreshToken("raw", member, family)); err != nil {
		t.Fatalf("Create: %v", err)
	}

	var stored []byte
	if err := pool.QueryRow(ctx, `SELECT token_hash FROM refresh_tokens`).Scan(&stored); err != nil {
		t.Fatalf("select: %v", err)
	}
	if string(stored) != string(domain.HashToken("raw")) || len(stored) != 32 {
		t.Fatalf("stored = %x, want sha256(raw)", stored)
	}

	got, err := repo.ByHash(ctx, domain.HashToken("raw"))
	if err != nil || got.MemberID != member.String() || got.FamilyID != family.String() || got.UsedAt != nil ||
		!got.CreatedAt.Equal(now) || !got.ExpiresAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("ByHash = %+v, %v", got, err)
	}
	if _, err := repo.ByHash(ctx, domain.HashToken("other")); !errors.Is(err, domain.ErrSessionNotFound) {
		t.Fatalf("unknown hash err = %v, want ErrSessionNotFound", err)
	}
}

func TestRefreshRepo_MarkUsedWorksOnceAndOnlyBeforeExpiry(t *testing.T) {
	ctx := context.Background()
	pool := db.NewTestDB(t)
	repo := NewRefreshRepo(db.NewTxManager(pool))
	member := seedMember(t, pool)
	for _, raw := range []string{"live", "stale"} {
		if err := repo.Create(ctx, refreshToken(raw, member, uuid.New())); err != nil {
			t.Fatalf("Create: %v", err)
		}
	}

	first := now.Add(time.Minute)
	if err := repo.MarkUsed(ctx, domain.HashToken("live"), first); err != nil {
		t.Fatalf("MarkUsed: %v", err)
	}
	for name, c := range map[string]struct {
		raw string
		at  time.Time
	}{
		"second use": {"live", first.Add(time.Second)},
		"at expiry":  {"stale", now.Add(time.Hour)},
		"unknown":    {"other", first},
	} {
		if err := repo.MarkUsed(ctx, domain.HashToken(c.raw), c.at); !errors.Is(err, domain.ErrSessionNotFound) {
			t.Errorf("%s: err = %v, want ErrSessionNotFound", name, err)
		}
	}
	got, err := repo.ByHash(ctx, domain.HashToken("live"))
	if err != nil || got.UsedAt == nil || !got.UsedAt.Equal(first) {
		t.Fatalf("used at %v, %v; want the first use", got.UsedAt, err)
	}
}

func TestRefreshRepo_SuccessorAndSupersede(t *testing.T) {
	ctx := context.Background()
	pool := db.NewTestDB(t)
	repo := NewRefreshRepo(db.NewTxManager(pool))
	member, family := seedMember(t, pool), uuid.New()
	for _, raw := range []string{"old", "next", "third"} {
		if err := repo.Create(ctx, refreshToken(raw, member, family)); err != nil {
			t.Fatalf("Create: %v", err)
		}
	}
	next, third := domain.HashToken("next"), domain.HashToken("third")
	wantNotFound := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, domain.ErrSessionNotFound) {
			t.Errorf("%s: err = %v, want ErrSessionNotFound", name, err)
		}
	}
	got, err := repo.ByHash(ctx, domain.HashToken("old"))
	if err != nil || got.SuccessorHash != nil || got.SupersededAt != nil {
		t.Fatalf("new token: successor %t, superseded %v, %v", got.SuccessorHash != nil, got.SupersededAt, err)
	}

	wantNotFound("successor of an unused token", repo.SetSuccessor(ctx, domain.HashToken("old"), next, now))
	if err := repo.MarkUsed(ctx, domain.HashToken("old"), now); err != nil {
		t.Fatalf("MarkUsed: %v", err)
	}
	wantNotFound("supersede a used token", repo.Supersede(ctx, domain.HashToken("old"), now))
	later := now.Add(time.Minute)
	for _, successor := range [][]byte{next, third} { // the second replaces the first
		if err := repo.SetSuccessor(ctx, domain.HashToken("old"), successor, later); err != nil {
			t.Fatalf("SetSuccessor: %v", err)
		}
	}
	got, err = repo.ByHash(ctx, domain.HashToken("old"))
	if err != nil || string(got.SuccessorHash) != string(third) || got.UsedAt == nil || !got.UsedAt.Equal(later) {
		t.Fatalf("used token: used at %v, %v; want the latest successor and time", got.UsedAt, err)
	}

	if err := repo.Supersede(ctx, next, later); err != nil {
		t.Fatalf("Supersede: %v", err)
	}
	wantNotFound("supersede twice", repo.Supersede(ctx, next, later))
	wantNotFound("supersede unknown", repo.Supersede(ctx, domain.HashToken("other"), later))
	got, err = repo.ByHash(ctx, next)
	if err != nil || got.UsedAt != nil || got.SupersededAt == nil || !got.SupersededAt.Equal(later) {
		t.Fatalf("superseded token: used %v, superseded %v, %v", got.UsedAt, got.SupersededAt, err)
	}
}

func TestRefreshRepo_Deletes(t *testing.T) {
	ctx := context.Background()
	pool := db.NewTestDB(t)
	repo := NewRefreshRepo(db.NewTxManager(pool))
	alice, bob := seedMember(t, pool), seedMember(t, pool)
	gone := uuid.New()
	for raw, c := range map[string]struct{ member, family uuid.UUID }{
		"a1": {alice, gone}, "a2": {alice, gone}, "a3": {alice, uuid.New()}, "b1": {bob, uuid.New()},
	} {
		if err := repo.Create(ctx, refreshToken(raw, c.member, c.family)); err != nil {
			t.Fatalf("Create %s: %v", raw, err)
		}
	}
	exists := func(raw string) bool {
		t.Helper()
		_, err := repo.ByHash(ctx, domain.HashToken(raw))
		if err != nil && !errors.Is(err, domain.ErrSessionNotFound) {
			t.Fatalf("ByHash: %v", err)
		}
		return err == nil
	}

	if err := repo.DeleteFamily(ctx, gone); err != nil {
		t.Fatalf("DeleteFamily: %v", err)
	}
	if exists("a1") || exists("a2") || !exists("a3") || !exists("b1") {
		t.Fatal("DeleteFamily must remove exactly that family")
	}
	if err := repo.DeleteAllForMember(ctx, alice); err != nil {
		t.Fatalf("DeleteAllForMember: %v", err)
	}
	if exists("a3") || !exists("b1") {
		t.Fatal("DeleteAllForMember must remove exactly that member's tokens")
	}
}
