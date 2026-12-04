package usecase

import (
	"context"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
)

// signIn signs the verified member in.
func (e *env) signIn(t *testing.T, email string) Tokens {
	t.Helper()
	tok, err := e.svc.SignIn(context.Background(), email, goodPassword)
	if err != nil {
		t.Fatalf("SignIn: %v", err)
	}
	return tok
}

// signedIn returns an env with one verified member who has just signed in.
func signedIn(t *testing.T) (*env, Tokens) {
	t.Helper()
	e := newEnv(t)
	e.signUpVerified(t, "a@x.com")
	return e, e.signIn(t, "a@x.com")
}

// mustRefresh renews and fails the test if that does not work.
func (e *env) mustRefresh(t *testing.T, raw string) Renewal {
	t.Helper()
	r, err := e.svc.Refresh(context.Background(), raw)
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	return r
}

func (e *env) refreshRow(t *testing.T, raw string) authdomain.RefreshToken {
	t.Helper()
	row, ok := e.refresh.rows[string(authdomain.HashToken(raw))]
	if !ok {
		t.Fatal("no refresh token stored under the hash of the raw value")
	}
	return row
}

// familyRows counts the sessions and refresh tokens of a family.
func (e *env) familyRows(family string) (sessions, refresh int) {
	for _, s := range e.sessions.rows {
		if s.FamilyID == family {
			sessions++
		}
	}
	for _, r := range e.refresh.rows {
		if r.FamilyID == family {
			refresh++
		}
	}
	return sessions, refresh
}

func (e *env) wantNoSession(t *testing.T, raw string) {
	t.Helper()
	if _, err := e.svc.Authenticate(context.Background(), raw); !errors.Is(err, authdomain.ErrSessionNotFound) {
		t.Fatalf("Authenticate = %v, want ErrSessionNotFound", err)
	}
}

func (e *env) wantNoRefresh(t *testing.T, raw string) {
	t.Helper()
	r, err := e.svc.Refresh(context.Background(), raw)
	if !errors.Is(err, authdomain.ErrSessionNotFound) || r.Tokens != (Tokens{}) || r.Member.ID != "" {
		t.Fatalf("got tokens: %t, err = %v; want nothing and ErrSessionNotFound", r.Tokens != (Tokens{}), err)
	}
}

func TestSession_ExpiresAfter15Minutes(t *testing.T) {
	e, tok := signedIn(t)
	ctx := context.Background()
	hash := authdomain.HashToken(tok.Session)
	created := e.sessions.rows[string(hash)]
	if got := created.ExpiresAt.Sub(created.CreatedAt); got != 15*time.Minute {
		t.Fatalf("session lifetime = %v, want 15m", got)
	}

	// Use never extends it.
	e.clock.t = e.clock.t.Add(15*time.Minute - time.Second)
	if _, err := e.svc.Authenticate(ctx, tok.Session); err != nil {
		t.Fatalf("just before expiry: %v", err)
	}
	if got := e.sessions.rows[string(hash)].ExpiresAt; !got.Equal(created.ExpiresAt) {
		t.Fatalf("expiry moved to %v, want %v", got, created.ExpiresAt)
	}
	e.clock.t = e.clock.t.Add(time.Second)
	e.wantNoSession(t, tok.Session)
	e.wantNoSession(t, "unknown")
}

func TestSignIn_StoresANewFamilyInOneTransaction(t *testing.T) {
	e := newEnv(t)
	e.signUpVerified(t, "a@x.com")
	e.tx.calls, e.members.ops = 0, nil
	tok := e.signIn(t, "a@x.com")

	if len(e.members.ops) != 1 || e.members.ops[0] != "Lock(tx)" {
		t.Fatalf("members %v, want the member locked in the transaction", e.members.ops)
	}
	if e.tx.calls != 1 || len(e.sessions.ops) != 1 || e.sessions.ops[0] != "Create(tx)" ||
		len(e.refresh.ops) != 1 || e.refresh.ops[0] != "Create(tx)" {
		t.Fatalf("tx calls = %d, sessions %v, refresh %v; want both created in one", e.tx.calls, e.sessions.ops, e.refresh.ops)
	}
	for _, raw := range []string{tok.Session, tok.Refresh} {
		if b, err := base64.RawURLEncoding.DecodeString(raw); err != nil || len(b) != 32 {
			t.Fatalf("token is not 32 base64url bytes: %d bytes, %v", len(b), err)
		}
	}
	if tok.Session == tok.Refresh {
		t.Fatal("session and refresh token must differ")
	}
	row := e.refreshRow(t, tok.Refresh)
	sess := e.sessions.rows[string(authdomain.HashToken(tok.Session))]
	if row.FamilyID == "" || row.FamilyID != sess.FamilyID || row.MemberID != sess.MemberID || row.UsedAt != nil ||
		!row.CreatedAt.Equal(e.clock.t) || row.ExpiresAt.Sub(row.CreatedAt) != 30*24*time.Hour {
		t.Fatalf("refresh row %+v, session %+v", row, sess)
	}
	if other := e.refreshRow(t, e.signIn(t, "a@x.com").Refresh); other.FamilyID == row.FamilyID {
		t.Fatal("every sign-in must start a new family")
	}

	e.refresh.createErr = errBoom
	got, err := e.svc.SignIn(context.Background(), "a@x.com", goodPassword)
	if !errors.Is(err, errBoom) || got != (Tokens{}) || e.tx.rollbacks != 1 {
		t.Fatalf("got tokens: %t, err = %v, rollbacks = %d; want a rolled back sign-in", got != (Tokens{}), err, e.tx.rollbacks)
	}
}

func TestRefresh_RotatesToken(t *testing.T) {
	e, tok := signedIn(t)
	family := e.refreshRow(t, tok.Refresh).FamilyID
	e.clock.t = e.clock.t.Add(20 * time.Minute)
	e.members.ops, e.sessions.ops, e.refresh.ops = nil, nil, nil
	e.tx.calls = 0

	r := e.mustRefresh(t, tok.Refresh)

	if r.Member.Email != "a@x.com" {
		t.Fatalf("member = %q", r.Member.Email)
	}
	if r.Tokens.Session == "" || r.Tokens.Refresh == "" ||
		r.Tokens.Session == tok.Session || r.Tokens.Refresh == tok.Refresh {
		t.Fatal("want a new session and a new refresh token")
	}
	if used := e.refreshRow(t, tok.Refresh).UsedAt; used == nil || !used.Equal(e.clock.t) {
		t.Fatalf("old token used at %v, want now", used)
	}
	next := e.refreshRow(t, r.Tokens.Refresh)
	if next.FamilyID != family || next.UsedAt != nil || !next.ExpiresAt.Equal(e.refreshRow(t, tok.Refresh).ExpiresAt) {
		t.Fatalf("new token %+v, want family %q, unused, the sign-in's expiry", next, family)
	}
	if m, err := e.svc.Authenticate(context.Background(), r.Tokens.Session); err != nil || m.Email != "a@x.com" {
		t.Fatalf("new session: %q, %v", m.Email, err)
	}
	if s := e.sessions.rows[string(authdomain.HashToken(r.Tokens.Session))]; s.FamilyID != family {
		t.Fatalf("new session family = %q, want %q", s.FamilyID, family)
	}
	if e.tx.calls != 1 || e.members.ops[0] != "Lock(tx)" || e.refresh.ops[0] != "MarkUsed(tx)" ||
		e.refresh.ops[1] != "Create(tx)" || e.sessions.ops[0] != "Create(tx)" {
		t.Fatalf("want one locked tx: calls=%d %v %v %v", e.tx.calls, e.members.ops, e.refresh.ops, e.sessions.ops)
	}
	// The chain goes on: the new token rotates in turn.
	e.clock.t = e.clock.t.Add(time.Hour)
	if again := e.mustRefresh(t, r.Tokens.Refresh); again.Tokens.Refresh == "" {
		t.Fatal("the new refresh token must rotate too")
	}
}

func TestRefresh_ReuseRevokesFamily(t *testing.T) {
	e, tok := signedIn(t)
	other := e.signIn(t, "a@x.com") // another family of the same member
	family := e.refreshRow(t, tok.Refresh).FamilyID
	r := e.mustRefresh(t, tok.Refresh)
	latest := e.mustRefresh(t, r.Tokens.Refresh) // the successor arrived and was used
	e.clock.t = e.clock.t.Add(11 * time.Second)

	e.wantNoRefresh(t, tok.Refresh)

	if e.tx.rollbacks != 0 {
		t.Fatal("the revocation was rolled back: the transaction must commit")
	}
	if s, rt := e.familyRows(family); s != 0 || rt != 0 {
		t.Fatalf("family has %d sessions and %d refresh tokens, want none", s, rt)
	}
	e.wantNoSession(t, tok.Session)
	e.wantNoSession(t, r.Tokens.Session)
	e.wantNoRefresh(t, r.Tokens.Refresh)
	e.wantNoSession(t, latest.Tokens.Session)
	e.wantNoRefresh(t, latest.Tokens.Refresh)
	if _, err := e.svc.Authenticate(context.Background(), other.Session); err != nil {
		t.Fatalf("another family's session was revoked: %v", err)
	}
	e.mustRefresh(t, other.Refresh)
}

func TestRefresh_ParallelUseWithinGrace(t *testing.T) {
	e, tok := signedIn(t)
	family := e.refreshRow(t, tok.Refresh).FamilyID
	first := e.mustRefresh(t, tok.Refresh)
	usedAt := e.clock.t

	for _, after := range []time.Duration{0, time.Second, 9 * time.Second} {
		e.clock.t = usedAt.Add(after)
		r := e.mustRefresh(t, tok.Refresh)
		if r.Member.Email != "a@x.com" || r.Tokens.Session == "" || r.Tokens.Session == first.Tokens.Session {
			t.Fatalf("after %v: want a new session for the member", after)
		}
		if r.Tokens.Refresh != "" {
			t.Fatalf("after %v: a grace renewal must not issue a refresh token", after)
		}
		if _, err := e.svc.Authenticate(context.Background(), r.Tokens.Session); err != nil {
			t.Fatalf("after %v: %v", after, err)
		}
		if s := e.sessions.rows[string(authdomain.HashToken(r.Tokens.Session))]; s.FamilyID != family {
			t.Fatalf("after %v: session family = %q, want %q", after, s.FamilyID, family)
		}
	}
	if _, rt := e.familyRows(family); rt != 2 {
		t.Fatalf("refresh tokens = %d, want the used one and its successor", rt)
	}
	// The grace period runs from the first use; later uses do not move it.
	if used := e.refreshRow(t, tok.Refresh).UsedAt; used == nil || !used.Equal(usedAt) {
		t.Fatalf("used at %v, want the first use %v", used, usedAt)
	}
	// Once the successor has been used, a later use of the old token is theft.
	e.mustRefresh(t, first.Tokens.Refresh)
	e.clock.t = usedAt.Add(11 * time.Second)
	e.wantNoRefresh(t, tok.Refresh)
}

func TestRefresh_GraceBoundary(t *testing.T) {
	tests := []struct {
		name   string
		after  time.Duration
		renews bool
	}{
		{"exactly 10 seconds", 10 * time.Second, true},
		{"just over 10 seconds", 10*time.Second + time.Nanosecond, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, tok := signedIn(t)
			family := e.refreshRow(t, tok.Refresh).FamilyID
			first := e.mustRefresh(t, tok.Refresh)
			e.mustRefresh(t, first.Tokens.Refresh) // so that later use is theft
			e.clock.t = e.clock.t.Add(tt.after)

			if tt.renews {
				if r := e.mustRefresh(t, tok.Refresh); r.Tokens.Session == "" || r.Tokens.Refresh != "" {
					t.Fatal("want a session only")
				}
				return
			}
			e.wantNoRefresh(t, tok.Refresh)
			if s, rt := e.familyRows(family); s != 0 || rt != 0 {
				t.Fatalf("family has %d sessions and %d refresh tokens, want none", s, rt)
			}
		})
	}
}

// A token that renews nothing and is not evidence of theft changes nothing.
func TestRefresh_RejectsWithoutWriting(t *testing.T) {
	tests := []struct {
		name  string
		token func(*testing.T, *env, Tokens) string
	}{
		{"unknown", func(*testing.T, *env, Tokens) string { return "unknown" }},
		{"empty", func(*testing.T, *env, Tokens) string { return "" }},
		{"a session token", func(_ *testing.T, _ *env, tok Tokens) string { return tok.Session }},
		{"expired", func(_ *testing.T, e *env, tok Tokens) string {
			e.clock.t = e.clock.t.Add(RefreshTTL)
			return tok.Refresh
		}},
		{"expired within the grace period", func(t *testing.T, e *env, tok Tokens) string {
			e.clock.t = e.clock.t.Add(RefreshTTL - time.Second)
			e.mustRefresh(t, tok.Refresh)
			e.clock.t = e.clock.t.Add(2 * time.Second)
			return tok.Refresh
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, tok := signedIn(t)
			raw := tt.token(t, e, tok)
			sessions, refresh := len(e.sessions.rows), len(e.refresh.rows)

			e.wantNoRefresh(t, raw)

			if len(e.sessions.rows) != sessions || len(e.refresh.rows) != refresh {
				t.Fatalf("rows changed: sessions %d -> %d, refresh %d -> %d",
					sessions, len(e.sessions.rows), refresh, len(e.refresh.rows))
			}
		})
	}
}

func TestRefresh_ValidUntilExpiry(t *testing.T) {
	e, tok := signedIn(t)
	e.clock.t = e.clock.t.Add(RefreshTTL - time.Second)
	e.mustRefresh(t, tok.Refresh)
}

// A used token is still evidence of reuse after it has expired.
func TestRefresh_ExpiredReuseStillRevokes(t *testing.T) {
	e, tok := signedIn(t)
	family := e.refreshRow(t, tok.Refresh).FamilyID
	e.clock.t = e.clock.t.Add(RefreshTTL - time.Hour)
	r := e.mustRefresh(t, tok.Refresh)
	e.clock.t = e.clock.t.Add(2 * time.Hour)

	e.wantNoRefresh(t, tok.Refresh)

	if s, rt := e.familyRows(family); s != 0 || rt != 0 {
		t.Fatalf("family has %d sessions and %d refresh tokens, want none", s, rt)
	}
	e.wantNoRefresh(t, r.Tokens.Refresh)
}

// What the token looked like before the lock was taken decides nothing.
func TestRefresh_DecidesFromStateReadUnderTheLock(t *testing.T) {
	t.Run("revoked while waiting", func(t *testing.T) {
		e, tok := signedIn(t)
		e.members.onLock = func() { clear(e.sessions.rows); clear(e.refresh.rows) }
		e.wantNoRefresh(t, tok.Refresh)
		if len(e.sessions.rows) != 0 || len(e.refresh.rows) != 0 {
			t.Fatal("a revoked token created rows")
		}
	})
	t.Run("used while waiting", func(t *testing.T) {
		e, tok := signedIn(t)
		e.members.onLock = func() {
			row := e.refreshRow(t, tok.Refresh)
			at := e.clock.t
			row.UsedAt = &at
			e.refresh.rows[string(row.TokenHash)] = row
		}
		if r := e.mustRefresh(t, tok.Refresh); r.Tokens.Session == "" || r.Tokens.Refresh != "" {
			t.Fatal("want a session only: another request already rotated the token")
		}
	})
}

func TestRefresh_FailureRollsBackAndIsNotSignedOut(t *testing.T) {
	e, tok := signedIn(t)
	e.refresh.createErr = errBoom
	r, err := e.svc.Refresh(context.Background(), tok.Refresh)
	if !errors.Is(err, errBoom) || errors.Is(err, authdomain.ErrSessionNotFound) || r.Tokens != (Tokens{}) {
		t.Fatalf("got tokens: %t, err = %v; want only the failure", r.Tokens != (Tokens{}), err)
	}
	if e.tx.rollbacks != 1 {
		t.Fatalf("rollbacks = %d, want 1", e.tx.rollbacks)
	}
}

func TestSignOut_RevokesFamily(t *testing.T) {
	// Each case returns the session and refresh values the browser presents.
	tests := []struct {
		name    string
		present func(*testing.T, *env, Tokens) (session, refresh string)
	}{
		{"refresh token only", func(_ *testing.T, _ *env, tok Tokens) (string, string) { return "", tok.Refresh }},
		{"used refresh token", func(t *testing.T, e *env, tok Tokens) (string, string) {
			e.mustRefresh(t, tok.Refresh)
			e.clock.t = e.clock.t.Add(time.Hour)
			return "", tok.Refresh
		}},
		{"session only", func(_ *testing.T, _ *env, tok Tokens) (string, string) { return tok.Session, "" }},
		{"expired session only", func(_ *testing.T, e *env, tok Tokens) (string, string) {
			e.clock.t = e.clock.t.Add(SessionTTL + time.Minute)
			return tok.Session, ""
		}},
		{"unknown refresh token, known session", func(_ *testing.T, _ *env, tok Tokens) (string, string) {
			return tok.Session, "unknown"
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, tok := signedIn(t)
			other := e.signIn(t, "a@x.com")
			family := e.refreshRow(t, tok.Refresh).FamilyID
			session, refresh := tt.present(t, e, tok)
			e.members.ops, e.sessions.ops, e.refresh.ops = nil, nil, nil

			if err := e.svc.SignOut(context.Background(), session, refresh); err != nil {
				t.Fatalf("SignOut: %v", err)
			}

			if s, rt := e.familyRows(family); s != 0 || rt != 0 {
				t.Fatalf("family has %d sessions and %d refresh tokens, want none", s, rt)
			}
			if s, rt := e.familyRows(e.refreshRow(t, other.Refresh).FamilyID); s != 1 || rt != 1 {
				t.Fatalf("other family has %d sessions and %d refresh tokens, want 1 and 1", s, rt)
			}
			if e.members.ops[0] != "Lock(tx)" || e.sessions.ops[0] != "DeleteFamily(tx)" ||
				e.refresh.ops[0] != "DeleteFamily(tx)" {
				t.Fatalf("want a locked tx: %v %v %v", e.members.ops, e.sessions.ops, e.refresh.ops)
			}
		})
	}
}

// The presented session goes even when it is not of the revoked family, as for
// a session from before families existed.
func TestSignOut_DeletesPresentedSession(t *testing.T) {
	e, tok := signedIn(t)
	key := string(authdomain.HashToken(tok.Session))
	old := e.sessions.rows[key]
	old.FamilyID = ""
	e.sessions.rows[key] = old

	if err := e.svc.SignOut(context.Background(), tok.Session, ""); err != nil {
		t.Fatalf("SignOut: %v", err)
	}
	e.wantNoSession(t, tok.Session)

	second := e.signIn(t, "a@x.com")
	third := e.signIn(t, "a@x.com")
	if err := e.svc.SignOut(context.Background(), third.Session, second.Refresh); err != nil {
		t.Fatalf("SignOut: %v", err)
	}
	e.wantNoRefresh(t, second.Refresh)
	e.wantNoSession(t, third.Session)
}

func TestResetPassword_RevokesRefreshTokens(t *testing.T) {
	e, first := signedIn(t)
	ctx := context.Background()
	second := e.signIn(t, "a@x.com")
	rotated := e.mustRefresh(t, second.Refresh)
	e.signUpVerified(t, "b@x.com")
	bystander := e.signIn(t, "b@x.com")

	if err := e.svc.RequestReset(ctx, "a@x.com"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.ConfirmReset(ctx, e.mailer.lastToken(t), "another good password"); err != nil {
		t.Fatal(err)
	}

	for _, raw := range []string{first.Refresh, second.Refresh, rotated.Tokens.Refresh} {
		e.wantNoRefresh(t, raw)
	}
	e.wantNoSession(t, rotated.Tokens.Session)
	if len(e.refresh.rows) != 1 {
		t.Fatalf("refresh tokens = %d, want only the other member's", len(e.refresh.rows))
	}
	e.mustRefresh(t, bystander.Refresh)
}
