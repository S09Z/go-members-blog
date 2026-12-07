package usecase

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	member "github.com/s09z/go-members-blog/internal/member/domain"
)

// Renewal is the outcome of a refresh: who is signed in, and the tokens to set.
type Renewal struct {
	Member member.Member
	Tokens Tokens
}

// Refresh renews a sign-in from its refresh token.
//
//   - An unused token is marked used and replaced: a new session and a new
//     refresh token in the same family.
//   - A token first used at most ReuseGrace ago belongs to a request sent at the
//     same moment as the one that used it: a new session only.
//   - A token used longer ago has been copied, so its whole family is revoked.
//
// What a renewal issues ends when the presented token does, so a sign-in ends
// RefreshTTL after it began.
//
// An unknown, expired or reused token returns authdomain.ErrSessionNotFound.
func (s *Service) Refresh(ctx context.Context, rawRefreshToken string) (Renewal, error) {
	hash := authdomain.HashToken(rawRefreshToken)
	// Read before waiting for the lock: the grace period is about when the
	// token was presented, not how long the request then queued.
	now := s.clock.Now()
	// This first read only says which member to lock.
	owner, err := s.refresh.ByHash(ctx, hash)
	if err != nil {
		return Renewal{}, fmt.Errorf("look up refresh token: %w", err)
	}
	memberID, err := uuid.Parse(owner.MemberID)
	if err != nil {
		return Renewal{}, fmt.Errorf("parse member id: %w", err)
	}

	var renewal Renewal
	var familyID uuid.UUID
	reused := false
	err = s.withMemberLock(ctx, memberID, func(ctx context.Context) error {
		// Read again: it may have been used or revoked while we waited.
		t, err := s.refresh.ByHash(ctx, hash)
		if err != nil {
			return fmt.Errorf("read refresh token: %w", err)
		}
		familyID, err = uuid.Parse(t.FamilyID)
		if err != nil {
			return fmt.Errorf("parse family id: %w", err)
		}
		switch {
		case t.UsedAt != nil && now.Sub(*t.UsedAt) > ReuseGrace:
			// Returning nil commits the revocation; the error comes afterwards.
			reused = true
			return s.revokeFamily(ctx, memberID, familyID)
		case !t.ExpiresAt.After(now):
			return authdomain.ErrSessionNotFound
		case t.UsedAt != nil:
			renewal.Tokens.Session, err = s.issueSession(ctx, memberID, familyID, now, t.ExpiresAt)
		default:
			if err := s.refresh.MarkUsed(ctx, hash, now); err != nil {
				return fmt.Errorf("use refresh token: %w", err)
			}
			renewal.Tokens, err = s.issueTokens(ctx, memberID, familyID, now, t.ExpiresAt)
		}
		if err != nil {
			return err
		}
		if renewal.Member, err = s.members.ByID(ctx, memberID); err != nil {
			return fmt.Errorf("load member: %w", err)
		}
		return nil
	})
	if err != nil {
		return Renewal{}, fmt.Errorf("renew session: %w", err)
	}
	if reused {
		// Logged only now that the transaction has committed. Never add a token,
		// a token hash or an email.
		s.log.WarnContext(ctx, "refresh token reused; sign-in revoked", "member_id", memberID, "family_id", familyID)
		return Renewal{}, authdomain.ErrSessionNotFound
	}
	return renewal, nil
}
