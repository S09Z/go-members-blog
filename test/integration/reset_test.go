package integration

import (
	"context"
	"errors"
	"testing"
	"time"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	authpg "github.com/s09z/go-members-blog/internal/auth/repository/postgres"
	"github.com/s09z/go-members-blog/internal/infrastructure/db"
)

func TestRequestReset_ConcurrentRequestsLeaveOneLiveLink(t *testing.T) {
	e := newRefreshEnv(t)
	const requests = 8
	for round := range 10 {
		errs := make([]error, requests)
		fns := make([]func(), requests)
		for i := range fns {
			fns[i] = func() { errs[i] = e.auth.RequestReset(context.Background(), memberEmail) }
		}

		together(fns...)

		if err := errors.Join(errs...); err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		var live int
		err := e.pool.QueryRow(context.Background(),
			`SELECT count(*) FROM email_tokens WHERE member_id = $1 AND purpose = $2 AND used_at IS NULL`,
			e.member, string(authdomain.PurposeReset)).Scan(&live)
		if err != nil {
			t.Fatalf("count reset tokens: %v", err)
		}
		if live != 1 {
			t.Fatalf("round %d: %d unused reset tokens, want exactly 1", round, live)
		}
	}
}

func TestConfirmReset_KillsEveryResetLink(t *testing.T) {
	e := newRefreshEnv(t)
	ctx := context.Background()
	reset := e.prepareReset(t)
	// A second link, stored directly: RequestReset would replace the first.
	raw, hash, err := authdomain.NewToken()
	if err != nil {
		t.Fatalf("new token: %v", err)
	}
	err = authpg.NewTokenRepo(db.NewTxManager(e.pool)).Create(ctx, authdomain.EmailToken{
		TokenHash: hash, MemberID: e.member, Purpose: authdomain.PurposeReset,
		ExpiresAt: e.clock.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("store second token: %v", err)
	}

	if err := reset(ctx); err != nil {
		t.Fatalf("reset: %v", err)
	}

	if err := e.auth.ConfirmReset(ctx, raw, "yet another passphrase 7"); !errors.Is(err, authdomain.ErrTokenInvalid) {
		t.Fatalf("second link: err = %v, want ErrTokenInvalid", err)
	}
}
