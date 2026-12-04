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
}

// NewGitHubService builds a GitHubService.
func NewGitHubService(provider GitHubProvider, members MemberRepository, accounts OAuthAccountRepository,
	tx TxRunner, clock Clock,
) *GitHubService {
	return &GitHubService{provider: provider, members: members, accounts: accounts, tx: tx, clock: clock}
}

// FinishGitHub validates a callback and exchanges its code. state comes from the
// query and cookieState from the browser's cookie; unless they match, nothing
// is sent to the provider and ErrOAuthCallback is returned.
//
// For now it only returns the access token. Profile fetch, account linking and
// session creation are added by later plan tasks.
func (s *GitHubService) FinishGitHub(ctx context.Context, state, cookieState, code, verifier string) (string, error) {
	// The empty check matters: two empty strings compare as equal.
	if cookieState == "" || subtle.ConstantTimeCompare([]byte(state), []byte(cookieState)) != 1 ||
		code == "" || verifier == "" {
		return "", authdomain.ErrOAuthCallback
	}
	token, err := s.provider.Exchange(ctx, code, verifier)
	if err != nil {
		return "", fmt.Errorf("exchange github code: %w", err)
	}
	return token, nil
}
