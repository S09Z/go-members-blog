package db

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/s09z/go-members-blog/db/migrations"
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

func TestMigrations_RefreshTokensCapsExistingSessions(t *testing.T) {
	pool := newSchema(t)
	ctx := context.Background()
	sqlDB := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = sqlDB.Close() })
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS)
	if err != nil {
		t.Fatalf("create provider: %v", err)
	}
	if _, err := provider.UpTo(ctx, 3); err != nil {
		t.Fatalf("migrate to 3: %v", err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO members (id, email) VALUES ('00000000-0000-0000-0000-0000000000a1', 'a@example.com');
		INSERT INTO sessions (token_hash, member_id, expires_at, created_at) VALUES
			('\x01', '00000000-0000-0000-0000-0000000000a1', now() + interval '30 days', now()),
			('\x02', '00000000-0000-0000-0000-0000000000a1', now() + interval '1 minute', now())`)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	if _, err := provider.UpTo(ctx, 4); err != nil {
		t.Fatalf("migrate to 4: %v", err)
	}

	var longCapped, shortKept, noFamily bool
	err = pool.QueryRow(ctx, `SELECT
		(SELECT expires_at > now() + interval '14 minutes' AND expires_at <= now() + interval '15 minutes'
			FROM sessions WHERE token_hash = '\x01'),
		(SELECT expires_at <= now() + interval '1 minute' FROM sessions WHERE token_hash = '\x02'),
		(SELECT bool_and(family_id IS NULL) FROM sessions)`).Scan(&longCapped, &shortKept, &noFamily)
	if err != nil || !longCapped || !shortKept || !noFamily {
		t.Fatalf("long capped %v, short kept %v, no family %v, %v", longCapped, shortKept, noFamily, err)
	}
	for _, index := range []string{"refresh_tokens_family_id_idx", "refresh_tokens_member_id_idx"} {
		var found bool
		err := pool.QueryRow(ctx, `SELECT to_regclass(current_schema() || '.' || $1) IS NOT NULL`, index).Scan(&found)
		if err != nil || !found {
			t.Errorf("index %s: found %v, %v", index, found, err)
		}
	}
	// Deleting a member takes their refresh tokens along.
	_, err = pool.Exec(ctx, `
		INSERT INTO refresh_tokens (token_hash, family_id, member_id, expires_at, created_at)
		VALUES ('\x03', gen_random_uuid(), '00000000-0000-0000-0000-0000000000a1', now(), now());
		DELETE FROM members`)
	if err != nil {
		t.Fatalf("cascade: %v", err)
	}
	var left int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM refresh_tokens`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("refresh tokens left = %d, %v", left, err)
	}

	if _, err := provider.DownTo(ctx, 3); err != nil {
		t.Fatalf("migrate down: %v", err)
	}
	if tableExists(t, pool, "refresh_tokens") {
		t.Fatal("down left refresh_tokens")
	}
	var familyColumns int
	err = pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'sessions' AND column_name = 'family_id'`).
		Scan(&familyColumns)
	if err != nil || familyColumns != 0 {
		t.Fatalf("down left sessions.family_id: %d, %v", familyColumns, err)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("migrate up again: %v", err)
	}
}

func TestMigrations_RefreshSuccessors(t *testing.T) {
	pool := newSchema(t)
	ctx := context.Background()
	sqlDB := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = sqlDB.Close() })
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS)
	if err != nil {
		t.Fatalf("create provider: %v", err)
	}
	if _, err := provider.UpTo(ctx, 4); err != nil {
		t.Fatalf("migrate to 4: %v", err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO members (id, email) VALUES ('00000000-0000-0000-0000-0000000000a1', 'a@example.com');
		INSERT INTO refresh_tokens (token_hash, family_id, member_id, expires_at, used_at, created_at) VALUES
			('\x01', '00000000-0000-0000-0000-0000000000f1', '00000000-0000-0000-0000-0000000000a1',
				now() + interval '1 day', now(), now())`)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	if _, err := provider.UpTo(ctx, 5); err != nil {
		t.Fatalf("migrate to 5: %v", err)
	}

	var unrecorded bool
	err = pool.QueryRow(ctx, `SELECT successor_hash IS NULL AND superseded_at IS NULL FROM refresh_tokens`).
		Scan(&unrecorded)
	if err != nil || !unrecorded {
		t.Fatalf("existing used token has no successor: %v, %v", unrecorded, err)
	}
	_, err = pool.Exec(ctx, `UPDATE refresh_tokens SET used_at = NULL, superseded_at = now()`)
	if err != nil {
		t.Fatalf("supersede: %v", err)
	}

	if _, err := provider.DownTo(ctx, 4); err != nil {
		t.Fatalf("migrate down: %v", err)
	}
	// The earlier code must not accept a superseded token as unused.
	var used bool
	if err := pool.QueryRow(ctx, `SELECT used_at IS NOT NULL FROM refresh_tokens`).Scan(&used); err != nil || !used {
		t.Fatalf("superseded token marked used by down: %v, %v", used, err)
	}
	var columns int
	err = pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'refresh_tokens'
			AND column_name IN ('successor_hash', 'superseded_at')`).Scan(&columns)
	if err != nil || columns != 0 {
		t.Fatalf("down left %d columns, %v", columns, err)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("migrate up again: %v", err)
	}
}

// A sign-in made before the 30-day limit ends 30 days after it began.
func TestMigrations_RefreshTokensCappedAt30DaysFromSignIn(t *testing.T) {
	pool := newSchema(t)
	ctx := context.Background()
	sqlDB := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = sqlDB.Close() })
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS)
	if err != nil {
		t.Fatalf("create provider: %v", err)
	}
	if _, err := provider.UpTo(ctx, 4); err != nil {
		t.Fatalf("migrate to 4: %v", err)
	}
	// Family f1 began 40 days ago and f2 20 days ago; f3 expires early already.
	_, err = pool.Exec(ctx, `
		INSERT INTO members (id, email) VALUES ('00000000-0000-0000-0000-0000000000a1', 'a@example.com');
		INSERT INTO refresh_tokens (token_hash, family_id, member_id, expires_at, used_at, created_at)
		SELECT v.hash, v.family::uuid, '00000000-0000-0000-0000-0000000000a1', now() + v.expires, NULL, now() - v.age
		FROM (VALUES
			('\x01'::bytea, '00000000-0000-0000-0000-0000000000f1', interval '-240 hours', interval '960 hours'),
			('\x02'::bytea, '00000000-0000-0000-0000-0000000000f1', interval '696 hours', interval '24 hours'),
			('\x03'::bytea, '00000000-0000-0000-0000-0000000000f2', interval '240 hours', interval '480 hours'),
			('\x04'::bytea, '00000000-0000-0000-0000-0000000000f2', interval '696 hours', interval '24 hours'),
			('\x05'::bytea, '00000000-0000-0000-0000-0000000000f3', interval '1 hour', interval '1 hour')
		) AS v(hash, family, expires, age)`)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	if _, err := provider.UpTo(ctx, 5); err != nil {
		t.Fatalf("migrate to 5: %v", err)
	}

	// now() differs between statements, so expiry is compared with created_at of
	// the family's first token.
	rows, err := pool.Query(ctx, `
		SELECT encode(t.token_hash, 'hex'),
			t.expires_at = (SELECT min(created_at) FROM refresh_tokens f WHERE f.family_id = t.family_id)
				+ interval '720 hours',
			t.expires_at = t.created_at + interval '2 hours'
		FROM refresh_tokens t ORDER BY t.token_hash`)
	if err != nil {
		t.Fatalf("select: %v", err)
	}
	defer rows.Close()
	capped := map[string]bool{"01": true, "02": true, "03": true, "04": true, "05": false}
	seen := 0
	for rows.Next() {
		var hash string
		var atCap, early bool
		if err := rows.Scan(&hash, &atCap, &early); err != nil {
			t.Fatalf("scan: %v", err)
		}
		seen++
		if atCap != capped[hash] {
			t.Errorf("token %s: at its family's cap = %v, want %v", hash, atCap, capped[hash])
		}
		if hash == "05" && !early {
			t.Error("token 05: an expiry before the cap must be kept")
		}
	}
	if err := rows.Err(); err != nil || seen != len(capped) {
		t.Fatalf("saw %d tokens, %v", seen, err)
	}
}
