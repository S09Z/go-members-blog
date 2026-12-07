package integration

import (
	"context"
	"testing"
	"time"

	authpg "github.com/s09z/go-members-blog/internal/auth/repository/postgres"
	authusecase "github.com/s09z/go-members-blog/internal/auth/usecase"
	"github.com/s09z/go-members-blog/internal/infrastructure/db"
	memberpg "github.com/s09z/go-members-blog/internal/member/repository/postgres"
)

type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

func TestGitHubLink_CreateStoresVerifiedPasswordlessMember(t *testing.T) {
	ctx := context.Background()
	pool := db.NewTestDB(t)
	tx := db.NewTxManager(pool)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	svc := authusecase.NewOAuthService(nil, memberpg.NewMemberRepo(tx), authpg.NewOAuthAccountRepo(tx),
		tx, fixedClock{now}, nil)
	profile := authusecase.ProviderProfile{
		Provider: authusecase.ProviderGitHub, ProviderUserID: "12345",
		Email: "New@Example.com", EmailVerified: true,
	}

	created, err := svc.LinkOAuth(ctx, profile)
	if err != nil {
		t.Fatalf("LinkOAuth: %v", err)
	}

	var (
		email      string
		noPassword bool
		verifiedAt *time.Time
	)
	err = pool.QueryRow(ctx,
		`SELECT email, password_hash IS NULL, email_verified_at FROM members WHERE id = $1`, created.ID).
		Scan(&email, &noPassword, &verifiedAt)
	if err != nil {
		t.Fatalf("select member: %v", err)
	}
	if email != "new@example.com" || !noPassword || verifiedAt == nil || !verifiedAt.Equal(now) {
		t.Fatalf("member row: email %q, no password %v, verified at %v", email, noPassword, verifiedAt)
	}

	var linkedID string
	err = pool.QueryRow(ctx,
		`SELECT member_id::text FROM oauth_accounts WHERE provider = 'github' AND provider_user_id = '12345'`).
		Scan(&linkedID)
	if err != nil || linkedID != created.ID {
		t.Fatalf("account row: member %q, %v; want %q", linkedID, err, created.ID)
	}

	// The next sign-in finds the same member and writes nothing new.
	again, err := svc.LinkOAuth(ctx, profile)
	if err != nil || again.ID != created.ID {
		t.Fatalf("second LinkOAuth: %q, %v; want %q", again.ID, err, created.ID)
	}
	var members, accounts int
	err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM members), (SELECT count(*) FROM oauth_accounts)`).
		Scan(&members, &accounts)
	if err != nil || members != 1 || accounts != 1 {
		t.Fatalf("members = %d, accounts = %d, %v; want 1 and 1", members, accounts, err)
	}
}

func TestOAuthLink_ProvidersShareMembersByEmailNotByUserID(t *testing.T) {
	ctx := context.Background()
	pool := db.NewTestDB(t)
	tx := db.NewTxManager(pool)
	svc := authusecase.NewOAuthService(nil, memberpg.NewMemberRepo(tx), authpg.NewOAuthAccountRepo(tx),
		tx, fixedClock{time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}, nil)
	link := func(provider, userID, email string) string {
		t.Helper()
		m, err := svc.LinkOAuth(ctx, authusecase.ProviderProfile{
			Provider: provider, ProviderUserID: userID, Email: email, EmailVerified: true,
		})
		if err != nil {
			t.Fatalf("LinkOAuth %s/%s: %v", provider, userID, err)
		}
		return m.ID
	}

	reader := link(authusecase.ProviderGitHub, "12345", "reader@example.com")
	// The same user id at the other provider is another account.
	other := link(authusecase.ProviderGoogle, "12345", "other@example.com")
	// The same verified email at the other provider is the same member.
	again := link(authusecase.ProviderGoogle, "g-2", "reader@example.com")
	if other == reader || again != reader {
		t.Fatalf("members: github %q, google same id %q, google same email %q", reader, other, again)
	}
	var members, accounts int
	err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM members), (SELECT count(*) FROM oauth_accounts)`).
		Scan(&members, &accounts)
	if err != nil || members != 2 || accounts != 3 {
		t.Fatalf("members = %d, accounts = %d, %v; want 2 and 3", members, accounts, err)
	}
}
