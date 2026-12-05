package usecase

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	member "github.com/s09z/go-members-blog/internal/member/domain"
)

func (e *env) signUpVerified(t *testing.T, email string) {
	t.Helper()
	if err := e.svc.SignUp(context.Background(), email, goodPassword); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.VerifyEmail(context.Background(), e.mailer.lastToken(t)); err != nil {
		t.Fatal(err)
	}
}

func TestSignUp_Validation(t *testing.T) {
	tests := []struct {
		name, email, password string
		want                  error
	}{
		{"bad email", "nope", goodPassword, member.ErrInvalidEmail},
		{"short password", "a@x.com", "short", authdomain.ErrWeakPassword},
		{"breached password", "a@x.com", "password1234567", authdomain.ErrBreachedPassword},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			e.breach.breached["password1234567"] = true
			if err := e.svc.SignUp(context.Background(), tc.email, tc.password); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if len(e.members.byID) != 0 || len(e.mailer.sent) != 0 {
				t.Fatal("nothing may be created or mailed on rejection")
			}
		})
	}
}

func TestSignUp_CreatesUnverifiedMemberAndMailsLink(t *testing.T) {
	e := newEnv(t)
	if err := e.svc.SignUp(context.Background(), "  A@X.com ", goodPassword); err != nil {
		t.Fatal(err)
	}
	m, err := e.members.ByEmail(context.Background(), "a@x.com")
	if err != nil {
		t.Fatal(err)
	}
	if m.IsVerified() || m.Tier != member.TierFree || m.PasswordHash != "h:"+goodPassword {
		t.Fatalf("unexpected member %+v", m)
	}
	if len(e.mailer.sent) != 1 || e.mailer.sent[0].To != "a@x.com" ||
		!strings.Contains(e.mailer.sent[0].TextBody, "https://blog.test/verify?token=") {
		t.Fatalf("unexpected mail %+v", e.mailer.sent)
	}
	// Only the hash is stored.
	raw := e.mailer.lastToken(t)
	if len(e.tokens.rows) != 1 || bytes.Contains(e.tokens.rows[0].TokenHash, []byte(raw)) ||
		!bytes.Equal(e.tokens.rows[0].TokenHash, authdomain.HashToken(raw)) {
		t.Fatal("token must be stored as its SHA-256 hash")
	}
	if got := e.tokens.rows[0].ExpiresAt.Sub(e.clock.t); got != VerifyTokenTTL {
		t.Fatalf("verify TTL = %v, want %v", got, VerifyTokenTTL)
	}
}

func TestSignUp_DuplicateDifferentCase(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	if err := e.svc.SignUp(ctx, "A@x.com", goodPassword); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SignUp(ctx, "a@x.com", goodPassword); err != nil {
		t.Fatalf("duplicate must return nil, got %v", err)
	}
	if len(e.members.byID) != 1 {
		t.Fatalf("members = %d, want 1", len(e.members.byID))
	}
	if len(e.mailer.sent) != 2 || !strings.Contains(e.mailer.sent[1].Subject, "already have an account") {
		t.Fatalf("second mail should say account exists: %+v", e.mailer.sent)
	}
	if strings.Contains(e.mailer.sent[1].TextBody, "token=") {
		t.Fatal("duplicate mail must not carry a token")
	}
}

func TestSignUp_BreachCheckerDownFailsOpen(t *testing.T) {
	e := newEnv(t)
	e.breach.err = errBoom
	if err := e.svc.SignUp(context.Background(), "a@x.com", goodPassword); err != nil {
		t.Fatalf("err = %v, want nil (fail open)", err)
	}
	if len(e.members.byID) != 1 {
		t.Fatal("member should be created")
	}
}

func TestVerifyEmail(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	if err := e.svc.SignUp(ctx, "a@x.com", goodPassword); err != nil {
		t.Fatal(err)
	}
	raw := e.mailer.lastToken(t)
	if err := e.svc.VerifyEmail(ctx, raw); err != nil {
		t.Fatal(err)
	}
	m, _ := e.members.ByEmail(ctx, "a@x.com")
	if !m.IsVerified() {
		t.Fatal("member should be verified")
	}
	if err := e.svc.VerifyEmail(ctx, "garbage"); !errors.Is(err, authdomain.ErrTokenInvalid) {
		t.Fatalf("unknown token err = %v", err)
	}
	// Token marked used and member verified happen in one transaction.
	if e.tx.calls != 1 || strings.Join(e.tokens.ops, ",") != "MarkUsed(tx)" ||
		strings.Join(e.members.ops, ",") != "Lock(tx),MarkVerified(tx)" {
		t.Fatalf("tx calls=%d tokens=%v members=%v", e.tx.calls, e.tokens.ops, e.members.ops)
	}
}

func TestTokenUse_SingleUseAndExpiry(t *testing.T) {
	t.Run("reuse", func(t *testing.T) {
		e := newEnv(t)
		ctx := context.Background()
		_ = e.svc.SignUp(ctx, "a@x.com", goodPassword)
		raw := e.mailer.lastToken(t)
		if err := e.svc.VerifyEmail(ctx, raw); err != nil {
			t.Fatal(err)
		}
		if err := e.svc.VerifyEmail(ctx, raw); !errors.Is(err, authdomain.ErrTokenInvalid) {
			t.Fatalf("reuse err = %v, want ErrTokenInvalid", err)
		}
	})
	t.Run("expiry", func(t *testing.T) {
		e := newEnv(t)
		ctx := context.Background()
		_ = e.svc.SignUp(ctx, "a@x.com", goodPassword)
		_ = e.svc.RequestReset(ctx, "a@x.com")
		raw := e.mailer.lastToken(t)
		e.clock.t = e.clock.t.Add(ResetTokenTTL + time.Minute) // 31 min
		if err := e.svc.ConfirmReset(ctx, raw, "another good password"); !errors.Is(err, authdomain.ErrTokenInvalid) {
			t.Fatalf("expired err = %v, want ErrTokenInvalid", err)
		}
	})
	t.Run("wrong purpose", func(t *testing.T) {
		e := newEnv(t)
		ctx := context.Background()
		_ = e.svc.SignUp(ctx, "a@x.com", goodPassword)
		raw := e.mailer.lastToken(t) // a verify token
		if err := e.svc.ConfirmReset(ctx, raw, "another good password"); !errors.Is(err, authdomain.ErrTokenInvalid) {
			t.Fatalf("err = %v, want ErrTokenInvalid", err)
		}
	})
	t.Run("lost race maps to the same error", func(t *testing.T) {
		if err := normalizeTokenErr(authdomain.ErrTokenUsed, "x"); !errors.Is(err, authdomain.ErrTokenInvalid) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestSignIn_UnknownEmailAndWrongPasswordSameError(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.signUpVerified(t, "a@x.com")
	tests := []struct{ name, email, password string }{
		{"unknown email", "ghost@x.com", goodPassword},
		{"malformed email", "not-an-email", goodPassword},
		{"wrong password", "a@x.com", "wrong password here"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e.hasher.verifies = 0
			tok, err := e.svc.SignIn(ctx, tc.email, tc.password)
			if !errors.Is(err, authdomain.ErrInvalidCredentials) || tok != (Tokens{}) {
				t.Fatalf("got tokens: %t, err=%v, want ErrInvalidCredentials", tok != (Tokens{}), err)
			}
			if e.hasher.verifies != 1 {
				t.Fatalf("verifies = %d, want exactly 1", e.hasher.verifies)
			}
		})
	}
}

func TestSignIn_Success(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.signUpVerified(t, "a@x.com")
	tok, err := e.svc.SignIn(ctx, "A@x.com", goodPassword)
	if err != nil {
		t.Fatal(err)
	}
	m, err := e.svc.Authenticate(ctx, tok.Session)
	if err != nil || m.Email != "a@x.com" {
		t.Fatalf("m=%+v err=%v", m, err)
	}
	s := e.sessions.rows[string(authdomain.HashToken(tok.Session))]
	if s.ExpiresAt.Sub(s.CreatedAt) != SessionTTL {
		t.Fatalf("session TTL = %v", s.ExpiresAt.Sub(s.CreatedAt))
	}
}

func TestSignIn_MemberWithoutPasswordCannotSignIn(t *testing.T) {
	e := newEnv(t)
	id := uuid.NewString()
	e.members.byID[id] = member.Member{ID: id, Email: "oauth@x.com"}
	e.hasher.verifies = 0
	if _, err := e.svc.SignIn(context.Background(), "oauth@x.com", ""); !errors.Is(err, authdomain.ErrInvalidCredentials) {
		t.Fatalf("err = %v", err)
	}
	if e.hasher.verifies != 1 {
		t.Fatalf("verifies = %d, want 1", e.hasher.verifies)
	}
}

func TestSignIn_RotatesSessionToken(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.signUpVerified(t, "a@x.com")
	a, err := e.svc.SignIn(ctx, "a@x.com", goodPassword)
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.svc.SignIn(ctx, "a@x.com", goodPassword)
	if err != nil {
		t.Fatal(err)
	}
	if a.Session == b.Session || a.Refresh == b.Refresh {
		t.Fatal("two sign-ins must produce different tokens")
	}
	for _, tok := range []string{a.Session, b.Session} {
		if _, err := e.svc.Authenticate(ctx, tok); err != nil {
			t.Fatalf("token should authenticate: %v", err)
		}
	}
}

// A password that was right when it was checked signs nobody in once a reset
// has replaced it.
func TestSignIn_PasswordChangedMeanwhileCreatesNothing(t *testing.T) {
	tests := []struct {
		name string
		when func(e *env, change func())
	}{
		{"during the verification", func(e *env, change func()) { e.hasher.onVerify = change }},
		{"while waiting for the lock", func(e *env, change func()) { e.members.onLock = change }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t)
			ctx := context.Background()
			e.signUpVerified(t, "a@x.com")
			m, err := e.members.ByEmail(ctx, "a@x.com")
			if err != nil {
				t.Fatal(err)
			}
			changed := false
			tt.when(e, func() {
				changed = true
				if err := e.members.SetPasswordHash(ctx, uuid.MustParse(m.ID), "h:another good password"); err != nil {
					t.Fatal(err)
				}
			})

			tok, err := e.svc.SignIn(ctx, "a@x.com", goodPassword)

			if !changed {
				t.Fatal("the password was never changed: the interleaving did not happen")
			}
			if !errors.Is(err, authdomain.ErrInvalidCredentials) || tok != (Tokens{}) {
				t.Fatalf("got tokens: %t, err = %v; want ErrInvalidCredentials", tok != (Tokens{}), err)
			}
			if len(e.sessions.rows) != 0 || len(e.refresh.rows) != 0 {
				t.Fatalf("sessions = %d, refresh tokens = %d, want none", len(e.sessions.rows), len(e.refresh.rows))
			}
			if e.hasher.verifies != 1 {
				t.Fatalf("verifies = %d, want exactly 1", e.hasher.verifies)
			}
		})
	}
}

func TestSignOut(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.signUpVerified(t, "a@x.com")
	tok, _ := e.svc.SignIn(ctx, "a@x.com", goodPassword)
	if err := e.svc.SignOut(ctx, tok.Session, tok.Refresh); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Authenticate(ctx, tok.Session); !errors.Is(err, authdomain.ErrSessionNotFound) {
		t.Fatalf("err = %v, want ErrSessionNotFound", err)
	}
	for _, c := range []struct{ session, refresh string }{
		{"never existed", "never existed"}, {"", ""}, {tok.Session, tok.Refresh},
	} {
		if err := e.svc.SignOut(ctx, c.session, c.refresh); err != nil {
			t.Fatalf("sign-out with unknown or empty tokens: %v", err)
		}
	}
}

func TestRequestReset(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.signUpVerified(t, "a@x.com")
	before := len(e.mailer.sent)
	for _, email := range []string{"ghost@x.com", "garbage"} {
		if err := e.svc.RequestReset(ctx, email); err != nil {
			t.Fatalf("%q err = %v, want nil", email, err)
		}
	}
	if len(e.mailer.sent) != before {
		t.Fatal("unknown email must not be mailed")
	}
	if err := e.svc.RequestReset(ctx, "A@x.com"); err != nil {
		t.Fatal(err)
	}
	if len(e.mailer.sent) != before+1 || !strings.Contains(e.mailer.sent[before].TextBody, "https://blog.test/reset/confirm?token=") {
		t.Fatalf("unexpected mail %+v", e.mailer.sent)
	}
	// A second request replaces the first link.
	first := e.mailer.lastToken(t)
	_ = e.svc.RequestReset(ctx, "a@x.com")
	if err := e.svc.ConfirmReset(ctx, first, "another good password"); !errors.Is(err, authdomain.ErrTokenInvalid) {
		t.Fatalf("superseded token err = %v", err)
	}
}

func TestResetPassword_RevokesOtherSessions(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.signUpVerified(t, "a@x.com")
	tok, _ := e.svc.SignIn(ctx, "a@x.com", goodPassword)
	_ = e.svc.RequestReset(ctx, "a@x.com")
	raw := e.mailer.lastToken(t)

	e.tx.calls = 0
	e.members.ops, e.tokens.ops, e.sessions.ops, e.refresh.ops = nil, nil, nil, nil
	// The lock comes first: nothing has been read or written under it yet.
	e.members.onLock = func() {
		if len(e.tokens.ops) != 0 || len(e.sessions.ops) != 0 || len(e.refresh.ops) != 0 {
			t.Errorf("writes before the lock: %v %v %v", e.tokens.ops, e.sessions.ops, e.refresh.ops)
		}
	}
	if err := e.svc.ConfirmReset(ctx, raw, "another good password"); err != nil {
		t.Fatal(err)
	}
	e.members.onLock = nil
	if e.tx.calls != 1 || e.tokens.ops[0] != "MarkUsed(tx)" ||
		strings.Join(e.members.ops, ",") != "Lock(tx),SetPasswordHash(tx)" ||
		e.sessions.ops[0] != "DeleteAllForMember(tx)" || e.refresh.ops[0] != "DeleteAllForMember(tx)" {
		t.Fatalf("every reset write must run in one locked tx: calls=%d %v %v %v %v",
			e.tx.calls, e.tokens.ops, e.members.ops, e.sessions.ops, e.refresh.ops)
	}
	if _, err := e.svc.Authenticate(ctx, tok.Session); !errors.Is(err, authdomain.ErrSessionNotFound) {
		t.Fatalf("old session err = %v, want ErrSessionNotFound", err)
	}
	if _, err := e.svc.SignIn(ctx, "a@x.com", goodPassword); !errors.Is(err, authdomain.ErrInvalidCredentials) {
		t.Fatal("old password must stop working")
	}
	if _, err := e.svc.SignIn(ctx, "a@x.com", "another good password"); err != nil {
		t.Fatalf("new password should work: %v", err)
	}
}

func TestConfirmReset_PasswordRules(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.signUpVerified(t, "a@x.com")
	_ = e.svc.RequestReset(ctx, "a@x.com")
	raw := e.mailer.lastToken(t)
	e.breach.breached["breached password!"] = true
	if err := e.svc.ConfirmReset(ctx, raw, "short"); !errors.Is(err, authdomain.ErrWeakPassword) {
		t.Fatalf("err = %v", err)
	}
	if err := e.svc.ConfirmReset(ctx, raw, "breached password!"); !errors.Is(err, authdomain.ErrBreachedPassword) {
		t.Fatalf("err = %v", err)
	}
	// Rejected passwords must not burn the token.
	if err := e.svc.ConfirmReset(ctx, raw, "another good password"); err != nil {
		t.Fatalf("token should still work: %v", err)
	}
}

func TestResendVerification(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	_ = e.svc.SignUp(ctx, "a@x.com", goodPassword)
	old := e.mailer.lastToken(t)
	m, _ := e.members.ByEmail(ctx, "a@x.com")
	id := uuid.MustParse(m.ID)

	if err := e.svc.ResendVerification(ctx, id); err != nil {
		t.Fatal(err)
	}
	if len(e.mailer.sent) != 2 {
		t.Fatalf("mails = %d, want 2", len(e.mailer.sent))
	}
	if err := e.svc.VerifyEmail(ctx, old); !errors.Is(err, authdomain.ErrTokenInvalid) {
		t.Fatalf("old token err = %v, want ErrTokenInvalid", err)
	}
	if err := e.svc.VerifyEmail(ctx, e.mailer.lastToken(t)); err != nil {
		t.Fatal(err)
	}
	// Already verified and unknown members: nothing sent, nil.
	for _, id := range []uuid.UUID{id, uuid.New()} {
		if err := e.svc.ResendVerification(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if len(e.mailer.sent) != 2 {
		t.Fatalf("mails = %d, want still 2", len(e.mailer.sent))
	}
}

func TestMailFailureIsReturned(t *testing.T) {
	e := newEnv(t)
	e.mailer.err = errBoom
	if err := e.svc.SignUp(context.Background(), "a@x.com", goodPassword); !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want mail error", err)
	}
}
