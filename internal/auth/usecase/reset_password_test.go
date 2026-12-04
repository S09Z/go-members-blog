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
