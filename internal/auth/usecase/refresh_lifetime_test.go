package usecase

import (
	"testing"
	"time"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
)

const signInLifetime = 30 * 24 * time.Hour

func TestRefresh_SignInEndsAfter30Days(t *testing.T) {
	e, tok := signedIn(t)
	end := e.clock.t.Add(signInLifetime)
	family := e.refreshRow(t, tok.Refresh).FamilyID
	raw := tok.Refresh
	for e.clock.t.Add(3 * 24 * time.Hour).Before(end) {
		e.clock.t = e.clock.t.Add(3 * 24 * time.Hour)
		raw = e.mustRefresh(t, raw).Tokens.Refresh
		if got := e.refreshRow(t, raw).ExpiresAt; !got.Equal(end) {
			t.Fatalf("renewed token expires %v, want the sign-in's end %v", got, end)
		}
	}

	e.clock.t = end

	e.wantNoRefresh(t, raw)
	for _, s := range e.sessions.rows {
		if s.FamilyID == family && s.ExpiresAt.After(end) {
			t.Fatalf("a session expires %v, after the sign-in ends %v", s.ExpiresAt, end)
		}
	}
}

// No way of renewing yields anything that outlives the sign-in.
func TestRefresh_RenewalNearTheEndDoesNotOutliveSignIn(t *testing.T) {
	const left = time.Minute
	tests := []struct {
		name  string
		renew func(t *testing.T, e *env, tok Tokens) Renewal
	}{
		{"rotation", func(t *testing.T, e *env, tok Tokens) Renewal {
			e.clock.t = e.clock.t.Add(signInLifetime - left)
			return e.mustRefresh(t, tok.Refresh)
		}},
		{"within the grace period", func(t *testing.T, e *env, tok Tokens) Renewal {
			e.clock.t = e.clock.t.Add(signInLifetime - left)
			e.mustRefresh(t, tok.Refresh)
			return e.mustRefresh(t, tok.Refresh)
		}},
		{"recovery", func(t *testing.T, e *env, tok Tokens) Renewal {
			e.clock.t = e.clock.t.Add(signInLifetime - left - beyondGrace)
			e.mustRefresh(t, tok.Refresh)
			e.clock.t = e.clock.t.Add(beyondGrace)
			return e.mustRefresh(t, tok.Refresh)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, tok := signedIn(t)
			end := e.clock.t.Add(signInLifetime)

			r := tt.renew(t, e, tok)

			s := e.sessions.rows[string(authdomain.HashToken(r.Tokens.Session))]
			if !s.ExpiresAt.Equal(end) {
				t.Fatalf("session expires %v, want the sign-in's end %v", s.ExpiresAt, end)
			}
			if r.Tokens.Refresh != "" {
				if got := e.refreshRow(t, r.Tokens.Refresh).ExpiresAt; !got.Equal(end) {
					t.Fatalf("refresh token expires %v, want %v", got, end)
				}
			}
			e.clock.t = end
			e.wantNoSession(t, r.Tokens.Session)
		})
	}
}
