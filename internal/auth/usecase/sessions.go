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

// Tokens are the raw values of the sign-in cookies. Refresh is empty when a
// renewal issued a session only.
type Tokens struct{ Session, Refresh string }

// startSession signs the member in: a new family with its first session and
// refresh token, stored together. Every call mints fresh tokens, so sign-in
// never reuses a pre-login value.
func (s *Service) startSession(ctx context.Context, memberID string) (Tokens, error) {
	id, err := uuid.Parse(memberID)
	if err != nil {
		return Tokens{}, fmt.Errorf("parse member id: %w", err)
	}
	var tokens Tokens
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		tokens, err = s.issueSignIn(ctx, id)
		return err
	})
	if err != nil {
		return Tokens{}, fmt.Errorf("start session: %w", err)
	}
	return tokens, nil
}

// issueSignIn stores the first session and refresh token of a new family. The
// sign-in ends RefreshTTL from now. It must run inside a transaction.
func (s *Service) issueSignIn(ctx context.Context, memberID uuid.UUID) (Tokens, error) {
	now := s.clock.Now()
	return s.issueTokens(ctx, memberID, uuid.New(), now, now.Add(RefreshTTL))
}

// issueTokens stores a new session and refresh token in the family, neither
// outliving end, the end of the sign-in. It must run inside a transaction. authdomain.HashToken of the returned refresh token is
// the hash it is stored under.
func (s *Service) issueTokens(ctx context.Context, memberID, familyID uuid.UUID, now, end time.Time) (Tokens, error) {
	session, err := s.issueSession(ctx, memberID, familyID, now, end)
	if err != nil {
		return Tokens{}, err
	}
	raw, hash, err := authdomain.NewToken()
	if err != nil {
		return Tokens{}, fmt.Errorf("new refresh token: %w", err)
	}
	err = s.refresh.Create(ctx, authdomain.RefreshToken{
		TokenHash: hash, FamilyID: familyID.String(), MemberID: memberID.String(),
		CreatedAt: now, ExpiresAt: end,
	})
	if err != nil {
		return Tokens{}, fmt.Errorf("store refresh token: %w", err)
	}
	return Tokens{Session: session, Refresh: raw}, nil
}

// issueSession stores a new session in the family and returns its raw token.
// The session does not outlive end, the end of the sign-in.
func (s *Service) issueSession(ctx context.Context, memberID, familyID uuid.UUID, now, end time.Time) (string, error) {
	raw, hash, err := authdomain.NewToken()
	if err != nil {
		return "", fmt.Errorf("new session token: %w", err)
	}
	expires := now.Add(SessionTTL)
	if end.Before(expires) {
		expires = end
	}
	if err := s.sessions.Create(ctx, hash, memberID, familyID, now, expires); err != nil {
		return "", fmt.Errorf("store session: %w", err)
	}
	return raw, nil
}

// CreateSessionFor signs in a member whose identity the caller has already
// established. It implements SessionCreator.
func (s *Service) CreateSessionFor(ctx context.Context, memberID string) (Tokens, error) {
	return s.startSession(ctx, memberID)
}

// SignOut deletes the presented session and revokes the sign-in it belongs to:
// the family of the refresh token, used or not, or else that of the session.
// Unknown and empty tokens are not an error.
func (s *Service) SignOut(ctx context.Context, rawSessionToken, rawRefreshToken string) error {
	sessionHash := authdomain.HashToken(rawSessionToken)
	memberID, familyID, err := s.familyOf(ctx, sessionHash, authdomain.HashToken(rawRefreshToken))
	if err != nil {
		return err
	}
	if familyID == "" { // nothing to revoke, so nothing to serialise
		if err := s.sessions.Delete(ctx, sessionHash); err != nil {
			return fmt.Errorf("delete session: %w", err)
		}
		return nil
	}
	owner, err := uuid.Parse(memberID)
	if err != nil {
		return fmt.Errorf("parse member id: %w", err)
	}
	family, err := uuid.Parse(familyID)
	if err != nil {
		return fmt.Errorf("parse family id: %w", err)
	}
	err = s.withMemberLock(ctx, owner, func(ctx context.Context) error {
		if err := s.revokeFamily(ctx, owner, family); err != nil {
			return err
		}
		if err := s.sessions.Delete(ctx, sessionHash); err != nil {
			return fmt.Errorf("delete session: %w", err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("sign out: %w", err)
	}
	return nil
}

// familyOf names the family to revoke at sign-out and its member. Both are
// empty when neither token leads to one. A token's member and family never
// change, so they can be read before the member is locked.
func (s *Service) familyOf(ctx context.Context, sessionHash, refreshHash []byte) (memberID, familyID string, err error) {
	t, err := s.refresh.ByHash(ctx, refreshHash)
	if err == nil {
		return t.MemberID, t.FamilyID, nil
	}
	if !errors.Is(err, authdomain.ErrSessionNotFound) {
		return "", "", fmt.Errorf("look up refresh token: %w", err)
	}
	// The zero time finds an expired session too: it may still be revoked.
	sess, err := s.sessions.ByHash(ctx, sessionHash, time.Time{})
	if errors.Is(err, authdomain.ErrSessionNotFound) {
		return "", "", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("look up session: %w", err)
	}
	return sess.MemberID, sess.FamilyID, nil
}

// withMemberLock runs fn in a transaction that holds the member's lock.
// Password sign-in, renewal, revocation, sign-out and password reset all use
// it, so none of them can add a token that another one, running at the same
// time, fails to delete.
func (s *Service) withMemberLock(ctx context.Context, memberID uuid.UUID, fn func(ctx context.Context) error) error {
	return s.tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.members.Lock(ctx, memberID); err != nil {
			return fmt.Errorf("lock member: %w", err)
		}
		return fn(ctx)
	})
}

// revokeFamily deletes a family's sessions and refresh tokens. It must run
// under the member's lock.
func (s *Service) revokeFamily(ctx context.Context, memberID, familyID uuid.UUID) error {
	if err := s.sessions.DeleteFamily(ctx, memberID, familyID); err != nil {
		return fmt.Errorf("revoke family sessions: %w", err)
	}
	if err := s.refresh.DeleteFamily(ctx, familyID); err != nil {
		return fmt.Errorf("revoke family refresh tokens: %w", err)
	}
	return nil
}

// Authenticate returns the member behind a live session, or
// ErrSessionNotFound. It never extends the session; Refresh renews it.
func (s *Service) Authenticate(ctx context.Context, rawSessionToken string) (member.Member, error) {
	sess, err := s.sessions.ByHash(ctx, authdomain.HashToken(rawSessionToken), s.clock.Now())
	if err != nil {
		return member.Member{}, err
	}
	id, err := uuid.Parse(sess.MemberID)
	if err != nil {
		return member.Member{}, fmt.Errorf("parse member id: %w", err)
	}
	m, err := s.members.ByID(ctx, id)
	if err != nil {
		return member.Member{}, fmt.Errorf("load member: %w", err)
	}
	return m, nil
}
