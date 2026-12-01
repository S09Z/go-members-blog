package usecase

import (
	"context"
	"errors"
	"fmt"
	"net/url"

	"github.com/google/uuid"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	member "github.com/s09z/go-members-blog/internal/member/domain"
)

// RequestReset mails a reset link when the email belongs to a member. It
// returns nil either way so the response never reveals which emails exist.
func (s *Service) RequestReset(ctx context.Context, email string) error {
	norm, err := member.NormalizeEmail(email)
	if err != nil {
		return nil
	}
	m, err := s.members.ByEmail(ctx, norm)
	if errors.Is(err, member.ErrMemberNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load member: %w", err)
	}
	id, err := uuid.Parse(m.ID)
	if err != nil {
		return fmt.Errorf("parse member id: %w", err)
	}
	if err := s.tokens.DeleteForMember(ctx, id, authdomain.PurposeReset); err != nil {
		return fmt.Errorf("delete old tokens: %w", err)
	}
	raw, err := s.issueToken(ctx, m.ID, authdomain.PurposeReset, ResetTokenTTL)
	if err != nil {
		return err
	}
	return s.send(ctx, m.Email, "Reset your password",
		"Choose a new password:\n"+s.baseURL+"/reset/confirm?token="+url.QueryEscape(raw)+"\n"+
			"The link works once and expires in 30 minutes. If you did not ask for it, ignore this email.\n")
}

// ConfirmReset sets a new password from a reset token. Marking the token used,
// storing the hash and revoking every session and refresh token happen in one
// transaction. A bad token returns ErrTokenInvalid.
func (s *Service) ConfirmReset(ctx context.Context, rawToken, newPassword string) error {
	if err := s.checkPassword(ctx, newPassword); err != nil {
		return err
	}
	hash, err := s.hasher.Hash(newPassword)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	_, err = s.consumeToken(ctx, rawToken, authdomain.PurposeReset, func(ctx context.Context, id uuid.UUID) error {
		if err := s.members.SetPasswordHash(ctx, id, hash); err != nil {
			return fmt.Errorf("set password hash: %w", err)
		}
		if err := s.sessions.DeleteAllForMember(ctx, id); err != nil {
			return fmt.Errorf("revoke sessions: %w", err)
		}
		if err := s.refresh.DeleteAllForMember(ctx, id); err != nil {
			return fmt.Errorf("revoke refresh tokens: %w", err)
		}
		return nil
	})
	return err
}
