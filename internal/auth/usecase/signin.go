package usecase

import (
	"context"
	"errors"
	"fmt"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	member "github.com/s09z/go-members-blog/internal/member/domain"
)

// SignIn checks the credentials and starts a new session, returning the raw
// tokens for the cookies. Unknown email and wrong password both return
// ErrInvalidCredentials, and exactly one password verification always runs.
func (s *Service) SignIn(ctx context.Context, email, password string) (Tokens, error) {
	encoded := s.dummyHash
	var m member.Member
	found := false
	if norm, err := member.NormalizeEmail(email); err == nil {
		got, err := s.members.ByEmail(ctx, norm)
		switch {
		case err == nil:
			m, found = got, got.PasswordHash != ""
			if found {
				encoded = got.PasswordHash
			}
		case !errors.Is(err, member.ErrMemberNotFound):
			return Tokens{}, fmt.Errorf("load member: %w", err)
		}
	}
	ok, err := s.hasher.Verify(password, encoded)
	if err != nil {
		return Tokens{}, fmt.Errorf("verify password: %w", err)
	}
	if !ok || !found {
		return Tokens{}, authdomain.ErrInvalidCredentials
	}
	return s.startSession(ctx, m.ID)
}
