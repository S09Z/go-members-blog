package usecase

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
)

// resetRequested is a service with a verified member who holds a reset link.
func resetRequested(t *testing.T) (e *env, token string) {
	t.Helper()
	e = newEnv(t)
	e.signUpVerified(t, "a@x.com")
	if err := e.svc.RequestReset(context.Background(), "a@x.com"); err != nil {
		t.Fatal(err)
	}
	return e, e.mailer.lastToken(t)
}

func TestConfirmReset_NotifiesTheMember(t *testing.T) {
	e, token := resetRequested(t)
	before := len(e.mailer.sent)

	if err := e.svc.ConfirmReset(context.Background(), token, "another good password"); err != nil {
		t.Fatal(err)
	}

	if len(e.mailer.sent) != before+1 {
		t.Fatalf("mails = %d, want one more than %d", len(e.mailer.sent), before)
	}
	got := e.mailer.sent[before]
	if got.To != "a@x.com" || got.Subject != "Your password was changed" {
		t.Fatalf("mail to %q subject %q", got.To, got.Subject)
	}
	for _, want := range []string{"password was changed", "signed out", "If you did not", "https://blog.test/reset\n"} {
		if !strings.Contains(got.TextBody, want) {
			t.Errorf("mail lacks %q: %q", want, got.TextBody)
		}
	}
	if strings.Contains(got.TextBody, "token") || strings.Contains(got.TextBody, token) {
		t.Error("the notice must carry no token")
	}
	if e.mailer.last.inTx {
		t.Error("the notice must be sent after the transaction")
	}
}

// The client may disconnect once the reset has committed.
func TestConfirmReset_NoticeSurvivesCancellation(t *testing.T) {
	e, token := resetRequested(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.members.onLock = cancel // the fake transaction commits all the same
	before := len(e.mailer.sent)

	if err := e.svc.ConfirmReset(ctx, token, "another good password"); err != nil {
		t.Fatal(err)
	}

	if len(e.mailer.sent) != before+1 {
		t.Fatal("no notice was sent")
	}
	if c := e.mailer.last; c.err != nil || c.until <= 0 || c.until > 10*time.Second {
		t.Fatalf("send context: err %v, deadline in %v; want live with at most 10s", c.err, c.until)
	}
}

func TestConfirmReset_NoticeFailureIsLoggedOnly(t *testing.T) {
	tests := []struct {
		name    string
		failure func(e *env)
	}{
		{"member cannot be loaded", func(e *env) { e.members.byIDErr = errBoom }},
		// A mail server's refusal may quote the recipient.
		{"mail cannot be sent", func(e *env) { e.mailer.err = fmt.Errorf("550 no such user <a@x.com>") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, token := resetRequested(t)
			var logs bytes.Buffer
			e.svc.log = slog.New(slog.NewTextHandler(&logs, nil))
			before := len(e.mailer.sent)
			tt.failure(e)

			if err := e.svc.ConfirmReset(context.Background(), token, "another good password"); err != nil {
				t.Fatalf("err = %v, want nil: the password is already changed", err)
			}

			if len(e.mailer.sent) != before {
				t.Fatal("a notice was recorded as sent")
			}
			if !strings.Contains(logs.String(), "level=ERROR") {
				t.Fatalf("failure not logged: %q", logs.String())
			}
			for _, secret := range []string{"a@x.com", token, "another good password"} {
				if strings.Contains(logs.String(), secret) {
					t.Fatalf("log leaked a private value: %q", logs.String())
				}
			}
		})
	}
}

func TestConfirmReset_FailureSendsNothing(t *testing.T) {
	tests := []struct {
		name, password string
		token          string // empty: the live one
		failure        func(e *env)
	}{
		{name: "weak password", password: "short"},
		{name: "unknown token", password: "another good password", token: "garbage"},
		{name: "commit fails", password: "another good password", failure: func(e *env) { e.tx.commitErr = errBoom }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, token := resetRequested(t)
			if tt.token != "" {
				token = tt.token
			}
			if tt.failure != nil {
				tt.failure(e)
			}
			before := len(e.mailer.sent)

			err := e.svc.ConfirmReset(context.Background(), token, tt.password)

			if err == nil || errors.Is(err, context.Canceled) {
				t.Fatalf("err = %v, want the reset's own failure", err)
			}
			if len(e.mailer.sent) != before {
				t.Fatalf("mailed after a failed reset: %q", e.mailer.sent[before].Subject)
			}
		})
	}
}

// Two requests at once must not each store a link, so the old ones are replaced
// under the member's lock. The mail waits for the commit.
func TestRequestReset_ReplacesTheLinkUnderTheMemberLock(t *testing.T) {
	e := newEnv(t)
	e.signUpVerified(t, "a@x.com")
	e.tx.calls, e.members.ops, e.tokens.made = 0, nil, nil
	e.members.onLock = func() {
		if len(e.tokens.made) != 0 {
			t.Errorf("token writes before the lock: %v", e.tokens.made)
		}
	}

	if err := e.svc.RequestReset(context.Background(), "a@x.com"); err != nil {
		t.Fatal(err)
	}

	if e.tx.calls != 1 || strings.Join(e.members.ops, ",") != "Lock(tx)" ||
		strings.Join(e.tokens.made, ",") != "DeleteForMember(tx),Create(tx)" {
		t.Fatalf("tx calls=%d members=%v tokens=%v", e.tx.calls, e.members.ops, e.tokens.made)
	}
	if e.mailer.last.inTx {
		t.Fatal("the link must be mailed outside the transaction")
	}
}

func TestRequestReset_FailedCommitSendsNothing(t *testing.T) {
	e := newEnv(t)
	e.signUpVerified(t, "a@x.com")
	e.tx.commitErr = errBoom
	before := len(e.mailer.sent)

	if err := e.svc.RequestReset(context.Background(), "a@x.com"); !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want the commit failure", err)
	}
	if len(e.mailer.sent) != before {
		t.Fatal("mailed a link that was never stored")
	}
}

func TestConfirmReset_DeletesEveryResetTokenOfTheMember(t *testing.T) {
	e, token := resetRequested(t)
	ctx := context.Background()
	m, err := e.members.ByEmail(ctx, "a@x.com")
	if err != nil {
		t.Fatal(err)
	}
	// Tokens beside the one being used: a second reset link, a verification
	// link and another member's reset link.
	store := func(memberID string, p authdomain.Purpose) string {
		t.Helper()
		raw, err := e.svc.issueToken(ctx, memberID, p, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	second := store(m.ID, authdomain.PurposeReset)
	verify := store(m.ID, authdomain.PurposeVerify)
	other := store(uuid.NewString(), authdomain.PurposeReset)
	e.tokens.made = nil

	if err := e.svc.ConfirmReset(ctx, token, "another good password"); err != nil {
		t.Fatal(err)
	}

	if strings.Join(e.tokens.made, ",") != "DeleteForMember(tx)" {
		t.Fatalf("tokens = %v, want the deletion inside the transaction", e.tokens.made)
	}
	for _, tt := range []struct {
		name, raw string
		purpose   authdomain.Purpose
		live      bool
	}{
		{"second reset link", second, authdomain.PurposeReset, false},
		{"verification link", verify, authdomain.PurposeVerify, true},
		{"another member's reset link", other, authdomain.PurposeReset, true},
	} {
		_, err := e.tokens.ByHash(ctx, authdomain.HashToken(tt.raw), tt.purpose, e.clock.Now())
		if (err == nil) != tt.live {
			t.Errorf("%s: live = %t, want %t", tt.name, err == nil, tt.live)
		}
	}
}

// A slow mail server must not hold the response past its minimum time.
func TestRequestReset_BoundsTheMailSend(t *testing.T) {
	e := newEnv(t)
	e.signUpVerified(t, "a@x.com")
	e.mailer.last = sendContext{}

	if err := e.svc.RequestReset(context.Background(), "a@x.com"); err != nil {
		t.Fatal(err)
	}

	if c := e.mailer.last; c.until <= 0 || c.until > 2500*time.Millisecond {
		t.Fatalf("send deadline in %v, want at most 2.5s", c.until)
	}
}
