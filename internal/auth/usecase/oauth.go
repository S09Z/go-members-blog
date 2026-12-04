package usecase

import (
	"context"
	"crypto/subtle"
	"fmt"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
)

// The provider names stored in oauth_accounts.
const (
	ProviderGitHub = "github"
	ProviderGoogle = "google"
)

// ProviderProfile is what sign-in needs to know about a provider account.
type ProviderProfile struct {
	Provider       string // ProviderGitHub or ProviderGoogle
	ProviderUserID string // the provider's own stable user id; it survives renames
	// Email links or creates a member only when EmailVerified says the provider
	// has verified it.
	Email         string
	EmailVerified bool
}

// OAuthProvider trades an authorization code for a token and reads the profile
// that token vouches for.
type OAuthProvider interface {
	Exchange(ctx context.Context, code, verifier string) (token string, err error)
	// Profile takes the PKCE verifier of the same attempt, for a provider that
	// binds its token to that attempt.
	Profile(ctx context.Context, token, verifier string) (ProviderProfile, error)
}

// OAuthService owns the decisions of the sign-in flow of one provider.
type OAuthService struct {
	provider OAuthProvider
	members  MemberRepository
	accounts OAuthAccountRepository
	tx       TxRunner
	clock    Clock
	sessions SessionCreator
}

// NewOAuthService builds an OAuthService.
func NewOAuthService(provider OAuthProvider, members MemberRepository, accounts OAuthAccountRepository,
	tx TxRunner, clock Clock, sessions SessionCreator,
) *OAuthService {
	return &OAuthService{
		provider: provider, members: members, accounts: accounts, tx: tx, clock: clock, sessions: sessions,
	}
}

// FinishSignIn completes a callback and returns the raw tokens of a new sign-in.
// state comes from the query and cookieState from the browser's cookie; unless
// they match, nothing is sent to the provider and ErrOAuthCallback is returned.
// Any failure creates no session. The provider's token is used only to read the
// profile and never leaves this call.
func (s *OAuthService) FinishSignIn(ctx context.Context, state, cookieState, code, verifier string) (Tokens, error) {
	// The empty check matters: two empty strings compare as equal.
	if cookieState == "" || subtle.ConstantTimeCompare([]byte(state), []byte(cookieState)) != 1 ||
		code == "" || verifier == "" {
		return Tokens{}, authdomain.ErrOAuthCallback
	}
	token, err := s.provider.Exchange(ctx, code, verifier)
	if err != nil {
		return Tokens{}, fmt.Errorf("exchange oauth code: %w", err)
	}
	profile, err := s.provider.Profile(ctx, token, verifier)
	if err != nil {
		return Tokens{}, fmt.Errorf("read provider profile: %w", err)
	}
	m, err := s.LinkOAuth(ctx, profile)
	if err != nil {
		return Tokens{}, err // LinkOAuth already says what failed
	}
	tokens, err := s.sessions.CreateSessionFor(ctx, m.ID)
	if err != nil {
		return Tokens{}, fmt.Errorf("create session: %w", err)
	}
	return tokens, nil
}
