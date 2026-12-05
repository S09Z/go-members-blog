package usecase

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	member "github.com/s09z/go-members-blog/internal/member/domain"
)

// VerifyEmail consumes a verification token and marks the member verified.
// Unknown, expired, wrong-purpose and already-used tokens all return
// ErrTokenInvalid.
func (s *Service) VerifyEmail(ctx context.Context, rawToken string) error {
	_, err := s.consumeToken(ctx, rawToken, authdomain.PurposeVerify, func(ctx context.Context, id uuid.UUID) error {
		if err := s.members.MarkVerified(ctx, id, s.clock.Now()); err != nil {
			return fmt.Errorf("mark verified: %w", err)
		}
		return nil
	})
	return err
}

// consumeToken looks the token up, then in one transaction, holding the
// member's lock, marks it used and runs after. Used and invalid tokens are the
// same outward failure.
func (s *Service) consumeToken(ctx context.Context, rawToken string, p authdomain.Purpose,
	after func(ctx context.Context, memberID uuid.UUID) error,
) (uuid.UUID, error) {
	hash := authdomain.HashToken(rawToken)
	tok, err := s.tokens.ByHash(ctx, hash, p, s.clock.Now())
	if err != nil {
		return uuid.Nil, normalizeTokenErr(err, "look up token")
	}
	id, err := uuid.Parse(tok.MemberID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("parse member id: %w", err)
	}
	err = s.withMemberLock(ctx, id, func(ctx context.Context) error {
		if err := s.tokens.MarkUsed(ctx, hash, s.clock.Now()); err != nil {
			return err
		}
		return after(ctx, id)
	})
	if err != nil {
		return uuid.Nil, normalizeTokenErr(err, "consume token")
	}
	return id, nil
}

func normalizeTokenErr(err error, what string) error {
	if errors.Is(err, authdomain.ErrTokenUsed) || errors.Is(err, authdomain.ErrTokenInvalid) ||
		errors.Is(err, authdomain.ErrTokenExpired) {
		return authdomain.ErrTokenInvalid
	}
	return fmt.Errorf("%s: %w", what, err)
}

// ResendVerification mails a fresh verification link, replacing earlier ones.
// It does nothing for unknown or already-verified members.
func (s *Service) ResendVerification(ctx context.Context, memberID uuid.UUID) error {
	m, err := s.members.ByID(ctx, memberID)
	if errors.Is(err, member.ErrMemberNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load member: %w", err)
	}
	if m.IsVerified() {
		return nil
	}
	if err := s.tokens.DeleteForMember(ctx, memberID, authdomain.PurposeVerify); err != nil {
		return fmt.Errorf("delete old tokens: %w", err)
	}
	return s.sendVerification(ctx, m)
}
