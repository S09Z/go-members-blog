package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/s09z/go-members-blog/internal/auth/domain"
	"github.com/s09z/go-members-blog/internal/infrastructure/db"
)

var now = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// seedMember inserts a bare member row so sessions and tokens can reference it.
func seedMember(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	id := uuid.New()
	_, err := pool.Exec(context.Background(),
		`INSERT INTO members (id, email) VALUES ($1, $2)`, id, id.String()+"@example.com")
	if err != nil {
		t.Fatalf("seed member: %v", err)
	}
	return id
}

func TestSessionRepo_StoresHashOnly(t *testing.T) {
	ctx := context.Background()
	pool := db.NewTestDB(t)
	repo := NewSessionRepo(db.NewTxManager(pool))
	memberID := seedMember(t, pool)

	hash := domain.HashToken("raw")
	if err := repo.Create(ctx, hash, memberID, uuid.New(), now, now.Add(time.Hour)); err != nil {
		t.Fatalf("Create: %v", err)
	}

	var stored []byte
	if err := pool.QueryRow(ctx, `SELECT token_hash FROM sessions`).Scan(&stored); err != nil {
		t.Fatalf("select: %v", err)
	}
	if string(stored) == "raw" || string(stored) != string(hash) || len(stored) != 32 {
		t.Fatalf("stored = %x, want sha256(raw) = %x", stored, hash)
	}
}

func TestSessionRepo_ByHash(t *testing.T) {
	ctx := context.Background()
	pool := db.NewTestDB(t)
	repo := NewSessionRepo(db.NewTxManager(pool))
	memberID := seedMember(t, pool)
	hash := domain.HashToken("raw")
	expires, family := now.Add(time.Hour), uuid.New()
	if err := repo.Create(ctx, hash, memberID, family, now, expires); err != nil {
		t.Fatalf("Create: %v", err)
	}

	tests := []struct {
		name    string
		hash    []byte
		at      time.Time
		wantErr error
	}{
		{"live session", hash, now.Add(time.Minute), nil},
		{"expired session", hash, expires.Add(time.Second), domain.ErrSessionNotFound},
		{"unknown hash", domain.HashToken("other"), now, domain.ErrSessionNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := repo.ByHash(ctx, tt.hash, tt.at)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if err == nil && (got.MemberID != memberID.String() || got.FamilyID != family.String() ||
				!got.ExpiresAt.Equal(expires)) {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestSessionRepo_Delete(t *testing.T) {
	ctx := context.Background()
	pool := db.NewTestDB(t)
	repo := NewSessionRepo(db.NewTxManager(pool))
	memberID := seedMember(t, pool)
	hash := domain.HashToken("raw")
	if err := repo.Create(ctx, hash, memberID, uuid.New(), now, now.Add(time.Hour)); err != nil {
		t.Fatalf("Create: %v", err)
	}

	if err := repo.Delete(ctx, hash); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := repo.ByHash(ctx, hash, now); !errors.Is(err, domain.ErrSessionNotFound) {
		t.Fatalf("after Delete err = %v, want ErrSessionNotFound", err)
	}
}

// A session from before families existed has none.
func TestSessionRepo_NullFamilyReadsAsEmpty(t *testing.T) {
	ctx := context.Background()
	pool := db.NewTestDB(t)
	repo := NewSessionRepo(db.NewTxManager(pool))
	memberID := seedMember(t, pool)
	hash := domain.HashToken("raw")
	_, err := pool.Exec(ctx, `INSERT INTO sessions (token_hash, member_id, expires_at, created_at)
		VALUES ($1, $2, $3, $4)`, hash, memberID, now.Add(time.Hour), now)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	got, err := repo.ByHash(ctx, hash, now)
	if err != nil || got.FamilyID != "" {
		t.Fatalf("family = %q, %v; want empty", got.FamilyID, err)
	}
}

func TestSessionRepo_DeleteFamily(t *testing.T) {
	ctx := context.Background()
	pool := db.NewTestDB(t)
	repo := NewSessionRepo(db.NewTxManager(pool))
	memberID := seedMember(t, pool)
	gone, kept := uuid.New(), uuid.New()
	for raw, family := range map[string]uuid.UUID{"g1": gone, "g2": gone, "k1": kept} {
		if err := repo.Create(ctx, domain.HashToken(raw), memberID, family, now, now.Add(time.Hour)); err != nil {
			t.Fatalf("Create %s: %v", raw, err)
		}
	}

	if err := repo.DeleteFamily(ctx, memberID, gone); err != nil {
		t.Fatalf("DeleteFamily: %v", err)
	}
	for _, raw := range []string{"g1", "g2"} {
		if _, err := repo.ByHash(ctx, domain.HashToken(raw), now); !errors.Is(err, domain.ErrSessionNotFound) {
			t.Fatalf("%s survived: %v", raw, err)
		}
	}
	if _, err := repo.ByHash(ctx, domain.HashToken("k1"), now); err != nil {
		t.Fatalf("another family's session was deleted: %v", err)
	}
}

func TestSessionRepo_DeleteAllForMember(t *testing.T) {
	ctx := context.Background()
	pool := db.NewTestDB(t)
	repo := NewSessionRepo(db.NewTxManager(pool))
	alice, bob := seedMember(t, pool), seedMember(t, pool)
	for _, c := range []struct {
		raw    string
		member uuid.UUID
	}{{"a1", alice}, {"a2", alice}, {"b1", bob}} {
		if err := repo.Create(ctx, domain.HashToken(c.raw), c.member, uuid.New(), now, now.Add(time.Hour)); err != nil {
			t.Fatalf("Create %s: %v", c.raw, err)
		}
	}

	if err := repo.DeleteAllForMember(ctx, alice); err != nil {
		t.Fatalf("DeleteAllForMember: %v", err)
	}
	for _, raw := range []string{"a1", "a2"} {
		if _, err := repo.ByHash(ctx, domain.HashToken(raw), now); !errors.Is(err, domain.ErrSessionNotFound) {
			t.Fatalf("%s survived: %v", raw, err)
		}
	}
	if _, err := repo.ByHash(ctx, domain.HashToken("b1"), now); err != nil {
		t.Fatalf("bob's session was deleted: %v", err)
	}
}
