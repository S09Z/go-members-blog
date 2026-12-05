package usecase

import (
	"context"
	"errors"
	"strings"
	"testing"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
)

const testAccessToken = "gho_test_access_token"

// fakeProvider is an OAuthProvider that logs its calls.
type fakeProvider struct {
	profile     ProviderProfile
	exchangeErr error
	profileErr  error
	calls       []string
}

func (f *fakeProvider) Exchange(context.Context, string, string) (string, error) {
	f.calls = append(f.calls, "Exchange")
	if f.exchangeErr != nil {
		return "", f.exchangeErr
	}
	return testAccessToken, nil
}

func (f *fakeProvider) Profile(_ context.Context, accessToken, verifier string) (ProviderProfile, error) {
	f.calls = append(f.calls, "Profile("+accessToken+","+verifier+")")
	if f.profileErr != nil {
		return ProviderProfile{}, f.profileErr
	}
	return f.profile, nil
}

// newFinishEnv wires an OAuthService to a real Service, which creates its
// sessions, over shared fakes.
func newFinishEnv(t *testing.T) (*env, *fakeProvider, *OAuthService) {
	t.Helper()
	e := newEnv(t)
	provider := &fakeProvider{profile: verifiedProfile("reader@example.com")}
	return e, provider, NewOAuthService(provider, e.members, newFakeOAuthAccounts(), e.tx, e.clock, e.svc)
}

func TestFinishSignIn_CreatesSessionForLinkedMember(t *testing.T) {
	e, provider, svc := newFinishEnv(t)
	ctx := context.Background()

	first, err := svc.FinishSignIn(ctx, "state", "state", "code", "verifier")
	if err != nil {
		t.Fatalf("FinishSignIn: %v", err)
	}
	if got, want := strings.Join(provider.calls, ","), "Exchange,Profile("+testAccessToken+",verifier)"; got != want {
		t.Fatalf("provider calls = %q, want %q", got, want)
	}
	if first.Session == "" || first.Refresh == "" || first.Session == testAccessToken || first.Refresh == testAccessToken {
		t.Fatal("want new tokens, not empty and not the access token")
	}
	m, err := e.members.ByEmail(ctx, "reader@example.com")
	if err != nil {
		t.Fatalf("linked member: %v", err)
	}
	sess, ok := e.sessions.rows[string(authdomain.HashToken(first.Session))]
	if !ok || len(e.sessions.rows) != 1 {
		t.Fatalf("sessions = %d, want one stored under the hash of the returned token", len(e.sessions.rows))
	}
	if sess.MemberID != m.ID || !sess.ExpiresAt.Equal(e.clock.t.Add(SessionTTL)) {
		t.Fatalf("session member %q expires %v, want %q and now+SessionTTL", sess.MemberID, sess.ExpiresAt, m.ID)
	}

	second, err := svc.FinishSignIn(ctx, "state", "state", "code", "verifier")
	if err != nil {
		t.Fatalf("second FinishSignIn: %v", err)
	}
	if second.Session == first.Session || len(e.sessions.rows) != 2 {
		t.Fatal("every sign-in must mint a new session token")
	}
	a := e.refresh.rows[string(authdomain.HashToken(first.Refresh))]
	b := e.refresh.rows[string(authdomain.HashToken(second.Refresh))]
	if a.FamilyID == "" || a.FamilyID == b.FamilyID || a.FamilyID != sess.FamilyID {
		t.Fatalf("families %q and %q, want one new family per sign-in", a.FamilyID, b.FamilyID)
	}
}

func TestFinishSignIn_FailureCreatesNoSession(t *testing.T) {
	const both = "Exchange,Profile(" + testAccessToken + ",verifier)"
	tests := []struct {
		name        string
		cookieState string
		setup       func(*env, *fakeProvider)
		wantErr     error
		wantCalls   string
	}{
		{"rejected state", "other", func(*env, *fakeProvider) {}, authdomain.ErrOAuthCallback, ""},
		{
			"exchange fails", "state",
			func(_ *env, p *fakeProvider) { p.exchangeErr = errBoom }, errBoom, "Exchange",
		},
		{
			"profile fails", "state",
			func(_ *env, p *fakeProvider) { p.profileErr = errBoom }, errBoom, both,
		},
		{
			"link fails", "state",
			func(_ *env, p *fakeProvider) {
				p.profile = ProviderProfile{Provider: ProviderGitHub, ProviderUserID: "12345"}
			},
			authdomain.ErrOAuthNoVerifiedEmail, both,
		},
		{
			"session fails", "state",
			func(e *env, _ *fakeProvider) { e.sessions.createErr = errBoom }, errBoom, both,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, provider, svc := newFinishEnv(t)
			tt.setup(e, provider)

			token, err := svc.FinishSignIn(context.Background(), "state", tt.cookieState, "code", "verifier")
			if !errors.Is(err, tt.wantErr) || token != (Tokens{}) {
				t.Fatalf("got tokens: %t, err = %v; want none and %v", token != (Tokens{}), err, tt.wantErr)
			}
			if strings.Contains(err.Error(), testAccessToken) {
				t.Fatal("the error carries the access token")
			}
			if got := strings.Join(provider.calls, ","); got != tt.wantCalls {
				t.Fatalf("provider calls = %q, want %q", got, tt.wantCalls)
			}
			if len(e.sessions.rows) != 0 || len(e.refresh.rows) != 0 {
				t.Fatalf("sessions = %d, refresh tokens = %d, want 0", len(e.sessions.rows), len(e.refresh.rows))
			}
		})
	}
}
