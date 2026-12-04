package usecase

import (
	"context"
	"errors"
	"strings"
	"testing"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
)

const testAccessToken = "gho_test_access_token"

// fakeProvider is a GitHubProvider that logs its calls.
type fakeProvider struct {
	profile     GitHubProfile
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

func (f *fakeProvider) Profile(_ context.Context, accessToken string) (GitHubProfile, error) {
	f.calls = append(f.calls, "Profile("+accessToken+")")
	if f.profileErr != nil {
		return GitHubProfile{}, f.profileErr
	}
	return f.profile, nil
}

// newFinishEnv wires a GitHubService to a real Service, which creates its
// sessions, over shared fakes.
func newFinishEnv(t *testing.T) (*env, *fakeProvider, *GitHubService) {
	t.Helper()
	e := newEnv(t)
	provider := &fakeProvider{profile: verifiedProfile("reader@example.com")}
	return e, provider, NewGitHubService(provider, e.members, newFakeOAuthAccounts(), e.tx, e.clock, e.svc)
}

func TestFinishGitHub_CreatesSessionForLinkedMember(t *testing.T) {
	e, provider, svc := newFinishEnv(t)
	ctx := context.Background()

	first, err := svc.FinishGitHub(ctx, "state", "state", "code", "verifier")
	if err != nil {
		t.Fatalf("FinishGitHub: %v", err)
	}
	if got, want := strings.Join(provider.calls, ","), "Exchange,Profile("+testAccessToken+")"; got != want {
		t.Fatalf("provider calls = %q, want %q", got, want)
	}
	if first == "" || first == testAccessToken {
		t.Fatal("want a new session token, not empty and not the access token")
	}
	m, err := e.members.ByEmail(ctx, "reader@example.com")
	if err != nil {
		t.Fatalf("linked member: %v", err)
	}
	sess, ok := e.sessions.rows[string(authdomain.HashToken(first))]
	if !ok || len(e.sessions.rows) != 1 {
		t.Fatalf("sessions = %d, want one stored under the hash of the returned token", len(e.sessions.rows))
	}
	if sess.MemberID != m.ID || !sess.ExpiresAt.Equal(e.clock.t.Add(SessionTTL)) {
		t.Fatalf("session member %q expires %v, want %q and now+SessionTTL", sess.MemberID, sess.ExpiresAt, m.ID)
	}

	second, err := svc.FinishGitHub(ctx, "state", "state", "code", "verifier")
	if err != nil {
		t.Fatalf("second FinishGitHub: %v", err)
	}
	if second == first || len(e.sessions.rows) != 2 {
		t.Fatal("every sign-in must mint a new session token")
	}
}

func TestFinishGitHub_FailureCreatesNoSession(t *testing.T) {
	const both = "Exchange,Profile(" + testAccessToken + ")"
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
			func(_ *env, p *fakeProvider) { p.profile = GitHubProfile{ProviderUserID: "12345"} },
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

			token, err := svc.FinishGitHub(context.Background(), "state", tt.cookieState, "code", "verifier")
			if !errors.Is(err, tt.wantErr) || token != "" {
				t.Fatalf("got a token: %t, err = %v; want no token and %v", token != "", err, tt.wantErr)
			}
			if strings.Contains(err.Error(), testAccessToken) {
				t.Fatal("the error carries the access token")
			}
			if got := strings.Join(provider.calls, ","); got != tt.wantCalls {
				t.Fatalf("provider calls = %q, want %q", got, tt.wantCalls)
			}
			if len(e.sessions.rows) != 0 {
				t.Fatalf("sessions = %d, want 0", len(e.sessions.rows))
			}
		})
	}
}
