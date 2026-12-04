package usecase

import (
	"context"
	"errors"
	"fmt"
	"time"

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
//   - A superseded token has been copied: its whole family is revoked.
//   - An unused token is marked used and replaced: a new session and a new
//     refresh token in the same family.
//   - A token rotated at most ReuseGrace ago belongs to a request sent at the
//     same moment as the one that rotated it: a new session only.
//   - A token rotated longer ago, whose successor nobody has presented, means
//     the browser never received that successor: it is superseded and the
//     token is replaced again.
//   - Any other token rotated longer ago has been copied: its whole family is
//     revoked.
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
	reused, recovered := false, false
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
		// Returning nil commits a revocation; the error comes afterwards.
		revoke := func() error {
			reused = true
			return s.revokeFamily(ctx, memberID, familyID)
		}
		switch {
		case t.SupersededAt != nil:
			return revoke()
		case t.UsedAt != nil && now.Sub(*t.UsedAt) > ReuseGrace:
			lost, err := s.successorUnpresented(ctx, t, now)
			if err != nil {
				return err
			}
			if !lost {
				return revoke()
			}
			recovered = true
			if err := s.refresh.Supersede(ctx, t.SuccessorHash, now); err != nil {
				return fmt.Errorf("supersede refresh token: %w", err)
			}
			if renewal.Tokens, err = s.replace(ctx, hash, memberID, familyID, now, t.ExpiresAt); err != nil {
				return err
			}
		case !t.ExpiresAt.After(now):
			return authdomain.ErrSessionNotFound
		case t.UsedAt != nil:
			if renewal.Tokens.Session, err = s.issueSession(ctx, memberID, familyID, now, t.ExpiresAt); err != nil {
				return err
			}
		default:
			if err := s.refresh.MarkUsed(ctx, hash, now); err != nil {
				return fmt.Errorf("use refresh token: %w", err)
			}
			if renewal.Tokens, err = s.replace(ctx, hash, memberID, familyID, now, t.ExpiresAt); err != nil {
				return err
			}
		}
		if renewal.Member, err = s.members.ByID(ctx, memberID); err != nil {
			return fmt.Errorf("load member: %w", err)
		}
		return nil
	})
	if err != nil {
		return Renewal{}, fmt.Errorf("renew session: %w", err)
	}
	// Logged only now that the transaction has committed. Never add a token, a
	// token hash or an email.
	if reused {
		s.log.WarnContext(ctx, "refresh token reused; sign-in revoked", "member_id", memberID, "family_id", familyID)
		return Renewal{}, authdomain.ErrSessionNotFound
	}
	if recovered {
		s.log.InfoContext(ctx, "lost refresh response recovered", "member_id", memberID, "family_id", familyID)
	}
	return renewal, nil
}

// successorUnpresented reports whether a used token may be replaced again: it
// has not expired, and the token that replaced it is still there, unused and
// not superseded.
func (s *Service) successorUnpresented(ctx context.Context, t authdomain.RefreshToken, now time.Time) (bool, error) {
	if !t.ExpiresAt.After(now) || len(t.SuccessorHash) == 0 {
		return false, nil
	}
	next, err := s.refresh.ByHash(ctx, t.SuccessorHash)
	if errors.Is(err, authdomain.ErrSessionNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read successor token: %w", err)
	}
	return next.UsedAt == nil && next.SupersededAt == nil, nil
}

// replace issues the successor of a used token, ending at end as that one does,
// and records it as such. It must run under the member's lock.
func (s *Service) replace(ctx context.Context, used []byte, memberID, familyID uuid.UUID, now, end time.Time) (Tokens, error) {
	tokens, err := s.issueTokens(ctx, memberID, familyID, now, end)
	if err != nil {
		return Tokens{}, err
	}
	if err := s.refresh.SetSuccessor(ctx, used, authdomain.HashToken(tokens.Refresh), now); err != nil {
		return Tokens{}, fmt.Errorf("record successor token: %w", err)
	}
	return tokens, nil
}
