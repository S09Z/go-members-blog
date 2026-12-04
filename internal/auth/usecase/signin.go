package usecase

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"

	"github.com/google/uuid"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	member "github.com/s09z/go-members-blog/internal/member/domain"
)

// SignIn checks the credentials and starts a new session, returning the raw
// tokens for the cookies. Unknown email and wrong password both return
// ErrInvalidCredentials, and exactly one password verification always runs.
// A password that a reset replaced while it was being checked is refused too.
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
	return s.startPasswordSession(ctx, m.ID, encoded)
}

// startPasswordSession signs the member in if their password hash is still the
// one the password was verified against. It holds the member's lock, so a
// password reset either has committed, and the hash differs, or runs afterwards
// and revokes these tokens.
func (s *Service) startPasswordSession(ctx context.Context, memberID, verifiedHash string) (Tokens, error) {
	id, err := uuid.Parse(memberID)
	if err != nil {
		return Tokens{}, fmt.Errorf("parse member id: %w", err)
	}
	var tokens Tokens
	err = s.withMemberLock(ctx, id, func(ctx context.Context) error {
		m, err := s.members.ByID(ctx, id)
		if err != nil {
			return fmt.Errorf("load member: %w", err)
		}
		if subtle.ConstantTimeCompare([]byte(m.PasswordHash), []byte(verifiedHash)) != 1 {
			return authdomain.ErrInvalidCredentials
		}
		tokens, err = s.issueTokens(ctx, id, uuid.New(), s.clock.Now())
		return err
	})
	if err != nil {
		return Tokens{}, fmt.Errorf("start session: %w", err)
	}
	return tokens, nil
}
