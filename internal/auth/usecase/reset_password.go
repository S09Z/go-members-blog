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
// Earlier links stop working: only the newest one is live.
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
	var raw string
	err = s.withMemberLock(ctx, id, func(ctx context.Context) error {
		if err := s.tokens.DeleteForMember(ctx, id, authdomain.PurposeReset); err != nil {
			return fmt.Errorf("delete old tokens: %w", err)
		}
		raw, err = s.issueToken(ctx, m.ID, authdomain.PurposeReset, ResetTokenTTL)
		return err
	})
	if err != nil {
		return fmt.Errorf("replace reset token: %w", err)
	}
	sendCtx, cancel := context.WithTimeout(ctx, ResetMailTimeout)
	defer cancel()
	return s.send(sendCtx, m.Email, "Reset your password",
		"Choose a new password:\n"+s.baseURL+"/reset/confirm?token="+url.QueryEscape(raw)+"\n"+
			"The link works once and expires in 30 minutes. If you did not ask for it, ignore this email.\n")
}

// ConfirmReset sets a new password from a reset token. Marking the token used,
// storing the hash, deleting the member's reset tokens and revoking every
// session and refresh token happen in one transaction. Once it has committed
// the member is mailed a notice, and a failure there is only logged. A bad
// token returns ErrTokenInvalid.
func (s *Service) ConfirmReset(ctx context.Context, rawToken, newPassword string) error {
	if err := s.checkPassword(ctx, newPassword); err != nil {
		return err
	}
	hash, err := s.hasher.Hash(newPassword)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	memberID, err := s.consumeToken(ctx, rawToken, authdomain.PurposeReset, func(ctx context.Context, id uuid.UUID) error {
		if err := s.members.SetPasswordHash(ctx, id, hash); err != nil {
			return fmt.Errorf("set password hash: %w", err)
		}
		if err := s.tokens.DeleteForMember(ctx, id, authdomain.PurposeReset); err != nil {
			return fmt.Errorf("delete reset tokens: %w", err)
		}
		if err := s.sessions.DeleteAllForMember(ctx, id); err != nil {
			return fmt.Errorf("revoke sessions: %w", err)
		}
		if err := s.refresh.DeleteAllForMember(ctx, id); err != nil {
			return fmt.Errorf("revoke refresh tokens: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.notifyPasswordChanged(ctx, memberID)
	return nil
}

// notifyPasswordChanged tells the member about a completed reset. The password
// is already changed, so a failure is logged and not returned, and a client
// that has gone away does not cancel the mail.
func (s *Service) notifyPasswordChanged(ctx context.Context, memberID uuid.UUID) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), noticeTimeout)
	defer cancel()
	m, err := s.members.ByID(ctx, memberID)
	if err != nil {
		s.log.ErrorContext(ctx, "load member for password notice", "member_id", memberID, "error", err)
		return
	}
	err = s.mailer.Send(ctx, Message{
		To: m.Email, Subject: "Your password was changed",
		TextBody: "Your password was changed and all sessions were signed out.\n" +
			"If you did not do this, reset your password now:\n" + s.baseURL + "/reset\n",
	})
	if err != nil {
		// The type only: a mail server's reply may quote the address.
		s.log.ErrorContext(ctx, "send password notice", "member_id", memberID, "error_type", fmt.Sprintf("%T", err))
	}
}
