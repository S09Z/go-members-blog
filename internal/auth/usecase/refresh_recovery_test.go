package usecase

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
)

// beyondGrace is long enough after a token's use to be outside ReuseGrace.
const beyondGrace = ReuseGrace + time.Second

// lostResponse signs in and renews once, without the browser ever receiving the
// answer: it still holds the first refresh token, beyond the grace period.
func lostResponse(t *testing.T) (e *env, held Tokens, lost Renewal) {
	t.Helper()
	e, held = signedIn(t)
	lost = e.mustRefresh(t, held.Refresh)
	e.clock.t = e.clock.t.Add(beyondGrace)
	return e, held, lost
}

func (e *env) wantRevoked(t *testing.T, family string) {
	t.Helper()
	if s, rt := e.familyRows(family); s != 0 || rt != 0 {
		t.Fatalf("family has %d sessions and %d refresh tokens, want none", s, rt)
	}
}

func TestRefresh_LostResponseRecovers(t *testing.T) {
	e, held, lost := lostResponse(t)
	family := e.refreshRow(t, held.Refresh).FamilyID

	r := e.mustRefresh(t, held.Refresh)

	if r.Member.Email != "a@x.com" || r.Tokens.Session == "" || r.Tokens.Refresh == "" ||
		r.Tokens.Refresh == lost.Tokens.Refresh || r.Tokens.Refresh == held.Refresh {
		t.Fatal("want a new session and a new refresh token")
	}
	next := e.refreshRow(t, r.Tokens.Refresh)
	if next.FamilyID != family || next.UsedAt != nil {
		t.Fatalf("new token: family %q, used %v; want family %q, unused", next.FamilyID, next.UsedAt, family)
	}
	// The family survives and the new token rotates in turn.
	e.clock.t = e.clock.t.Add(time.Hour)
	if again := e.mustRefresh(t, r.Tokens.Refresh); again.Tokens.Refresh == "" {
		t.Fatal("the recovered refresh token must rotate")
	}
}

func TestRefresh_TwoRecoveriesInARow(t *testing.T) {
	e, held, _ := lostResponse(t)
	e.mustRefresh(t, held.Refresh) // this answer is lost too
	e.clock.t = e.clock.t.Add(beyondGrace)

	r := e.mustRefresh(t, held.Refresh)

	if r.Tokens.Refresh == "" {
		t.Fatal("want a new refresh token")
	}
	e.clock.t = e.clock.t.Add(time.Hour)
	e.mustRefresh(t, r.Tokens.Refresh)
}

// A recovery counts as the latest use, so requests sent at the same moment with
// the same old token do not supersede each other's tokens.
func TestRefresh_GraceRunsFromTheRecovery(t *testing.T) {
	e, held, _ := lostResponse(t)
	recovered := e.mustRefresh(t, held.Refresh)
	at := e.clock.t

	for _, after := range []time.Duration{0, time.Second, ReuseGrace} {
		e.clock.t = at.Add(after)
		if r := e.mustRefresh(t, held.Refresh); r.Tokens.Session == "" || r.Tokens.Refresh != "" {
			t.Fatalf("after %v: want a session only", after)
		}
	}
	e.mustRefresh(t, recovered.Tokens.Refresh)
}

// A thief used the old token while the real browser held its successor: the
// browser then shows up with the superseded token.
func TestRefresh_SupersededTokenRevokesFamily(t *testing.T) {
	tests := []struct {
		name  string
		after time.Duration
	}{
		{"at once", 0},
		{"within the grace period", time.Second},
		{"much later", 24 * time.Hour},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, held, lost := lostResponse(t)
			other := e.signIn(t, "a@x.com")
			family := e.refreshRow(t, held.Refresh).FamilyID
			thief := e.mustRefresh(t, held.Refresh)
			e.clock.t = e.clock.t.Add(tt.after)

			e.wantNoRefresh(t, lost.Tokens.Refresh)

			if e.tx.rollbacks != 0 {
				t.Fatal("the revocation was rolled back: the transaction must commit")
			}
			e.wantRevoked(t, family)
			e.wantNoSession(t, thief.Tokens.Session)
			e.wantNoRefresh(t, thief.Tokens.Refresh)
			e.mustRefresh(t, other.Refresh)
		})
	}
}

func TestSignOut_WithSupersededTokenRevokesFamily(t *testing.T) {
	e, held, lost := lostResponse(t)
	family := e.refreshRow(t, held.Refresh).FamilyID
	recovered := e.mustRefresh(t, held.Refresh)

	if err := e.svc.SignOut(context.Background(), "", lost.Tokens.Refresh); err != nil {
		t.Fatalf("SignOut: %v", err)
	}

	e.wantRevoked(t, family)
	e.wantNoRefresh(t, recovered.Tokens.Refresh)
}

// Beyond the grace period an old token renews only when its successor is still
// there for the browser never to have received.
func TestRefresh_OldTokenThatCannotRecoverRevokesFamily(t *testing.T) {
	tests := []struct {
		name    string
		prepare func(t *testing.T, e *env, held Tokens, lost Renewal)
	}{
		{"successor already used", func(t *testing.T, e *env, _ Tokens, lost Renewal) {
			e.mustRefresh(t, lost.Tokens.Refresh)
		}},
		{"successor superseded", func(t *testing.T, e *env, _ Tokens, lost Renewal) {
			row := e.refreshRow(t, lost.Tokens.Refresh)
			at := e.clock.t
			row.SupersededAt = &at
			e.refresh.rows[string(row.TokenHash)] = row
		}},
		{"successor missing", func(_ *testing.T, e *env, _ Tokens, lost Renewal) {
			delete(e.refresh.rows, string(authdomain.HashToken(lost.Tokens.Refresh)))
		}},
		{"no successor recorded", func(t *testing.T, e *env, held Tokens, _ Renewal) {
			row := e.refreshRow(t, held.Refresh)
			row.SuccessorHash = nil
			e.refresh.rows[string(row.TokenHash)] = row
		}},
		{"expired", func(_ *testing.T, e *env, _ Tokens, _ Renewal) {
			e.clock.t = e.clock.t.Add(RefreshTTL)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, held, lost := lostResponse(t)
			family := e.refreshRow(t, held.Refresh).FamilyID
			tt.prepare(t, e, held, lost)
			e.clock.t = e.clock.t.Add(beyondGrace)

			e.wantNoRefresh(t, held.Refresh)

			if e.tx.rollbacks != 0 {
				t.Fatal("the revocation was rolled back: the transaction must commit")
			}
			e.wantRevoked(t, family)
		})
	}
}

func TestRefresh_RecoveryRecordsTheReplacement(t *testing.T) {
	e, held, lost := lostResponse(t)
	e.members.ops, e.sessions.ops, e.refresh.ops = nil, nil, nil
	e.tx.calls = 0

	r := e.mustRefresh(t, held.Refresh)

	old := e.refreshRow(t, held.Refresh)
	if old.UsedAt == nil || !old.UsedAt.Equal(e.clock.t) ||
		string(old.SuccessorHash) != string(authdomain.HashToken(r.Tokens.Refresh)) {
		t.Fatalf("old token used at %v: want now, with the new token as successor", old.UsedAt)
	}
	if s := e.refreshRow(t, lost.Tokens.Refresh).SupersededAt; s == nil || !s.Equal(e.clock.t) {
		t.Fatalf("lost token superseded at %v, want now", s)
	}
	want := []string{"Supersede(tx)", "Create(tx)", "SetSuccessor(tx)"}
	if e.tx.calls != 1 || e.members.ops[0] != "Lock(tx)" || !slices.Equal(e.refresh.ops, want) ||
		!slices.Equal(e.sessions.ops, []string{"Create(tx)"}) {
		t.Fatalf("want one locked tx: calls=%d %v %v %v", e.tx.calls, e.members.ops, e.refresh.ops, e.sessions.ops)
	}
}

// The fake transaction cannot undo writes; the integration test shows that the
// real one does. Here: the failure reaches the transaction and the caller.
func TestRefresh_FailedRecoveryRollsBackAndIsNotSignedOut(t *testing.T) {
	tests := []struct {
		name     string
		sabotage func(*env)
	}{
		{"superseding", func(e *env) { e.refresh.supersedeErr = errBoom }},
		{"storing the session", func(e *env) { e.sessions.createErr = errBoom }},
		{"storing the refresh token", func(e *env) { e.refresh.createErr = errBoom }},
		{"recording the successor", func(e *env) { e.refresh.successorErr = errBoom }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, held, _ := lostResponse(t)
			tt.sabotage(e)

			r, err := e.svc.Refresh(context.Background(), held.Refresh)

			if !errors.Is(err, errBoom) || errors.Is(err, authdomain.ErrSessionNotFound) || r.Tokens != (Tokens{}) {
				t.Fatalf("got tokens: %t, err = %v; want only the failure", r.Tokens != (Tokens{}), err)
			}
			if e.tx.rollbacks != 1 {
				t.Fatalf("rollbacks = %d, want 1", e.tx.rollbacks)
			}
		})
	}
}
