package usecase

import (
	"context"
	"crypto/subtle"
	"fmt"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
)

// GitHubProfile is what sign-in needs to know about a GitHub account.
type GitHubProfile struct {
	ProviderUserID string // GitHub's numeric user id; it survives renames
	// PrimaryVerifiedEmail is empty, and PrimaryVerified false, unless the
	// account's primary address is verified by GitHub.
	PrimaryVerifiedEmail string
	PrimaryVerified      bool
}

// GitHubProvider trades an authorization code for an access token and reads
// the profile that token belongs to.
type GitHubProvider interface {
	Exchange(ctx context.Context, code, verifier string) (accessToken string, err error)
	Profile(ctx context.Context, accessToken string) (GitHubProfile, error)
}

// GitHubService owns the decisions of the GitHub sign-in flow.
type GitHubService struct {
	provider GitHubProvider
	members  MemberRepository
	accounts OAuthAccountRepository
	tx       TxRunner
	clock    Clock
	sessions SessionCreator
}

// NewGitHubService builds a GitHubService.
func NewGitHubService(provider GitHubProvider, members MemberRepository, accounts OAuthAccountRepository,
	tx TxRunner, clock Clock, sessions SessionCreator,
) *GitHubService {
	return &GitHubService{
		provider: provider, members: members, accounts: accounts, tx: tx, clock: clock, sessions: sessions,
	}
}

// FinishGitHub completes a callback and returns the raw token of a new session.
// state comes from the query and cookieState from the browser's cookie; unless
// they match, nothing is sent to the provider and ErrOAuthCallback is returned.
// Any failure creates no session. The access token is used only to read the
// profile and never leaves this call.
func (s *GitHubService) FinishGitHub(ctx context.Context, state, cookieState, code, verifier string) (string, error) {
	// The empty check matters: two empty strings compare as equal.
	if cookieState == "" || subtle.ConstantTimeCompare([]byte(state), []byte(cookieState)) != 1 ||
		code == "" || verifier == "" {
		return "", authdomain.ErrOAuthCallback
	}
	accessToken, err := s.provider.Exchange(ctx, code, verifier)
	if err != nil {
		return "", fmt.Errorf("exchange github code: %w", err)
	}
	profile, err := s.provider.Profile(ctx, accessToken)
	if err != nil {
		return "", fmt.Errorf("read github profile: %w", err)
	}
	m, err := s.LinkGitHub(ctx, profile)
	if err != nil {
		return "", err // LinkGitHub already says what failed
	}
	session, err := s.sessions.CreateSessionFor(ctx, m.ID)
	if err != nil {
		return "", fmt.Errorf("create session: %w", err)
	}
	return session, nil
}
