package db

import (
	"context"
	"testing"
)

func TestMigrations_AuthTablesExist(t *testing.T) {
	pool := NewTestDB(t)
	for _, table := range []string{"members", "sessions", "email_tokens"} {
		if !tableExists(t, pool, table) {
			t.Errorf("table %s does not exist", table)
		}
	}
}

func TestMigrations_OAuthAccountsExist(t *testing.T) {
	pool := NewTestDB(t)
	if !tableExists(t, pool, "oauth_accounts") {
		t.Fatal("table oauth_accounts does not exist")
	}
	ctx := context.Background()
	id := "00000000-0000-0000-0000-0000000000a1"
	if _, err := pool.Exec(ctx, `INSERT INTO members (id, email) VALUES ($1, 'oauth-check@example.com')`, id); err != nil {
		t.Fatalf("insert member: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO oauth_accounts (member_id, provider, provider_user_id) VALUES ($1, 'bitbucket', '1')`, id); err == nil {
		t.Error("insert with provider bitbucket succeeded, want CHECK violation")
	}
	if _, err := pool.Exec(ctx, `INSERT INTO oauth_accounts (member_id, provider, provider_user_id) VALUES ($1, 'github', '1')`, id); err != nil {
		t.Errorf("insert with provider github: %v", err)
	}
}
