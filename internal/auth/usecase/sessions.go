package usecase

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	member "github.com/s09z/go-members-blog/internal/member/domain"
)

// startSession stores a new session for the member and returns its raw token.
// Every call mints a fresh token, so sign-in never reuses a pre-login value.
func (s *Service) startSession(ctx context.Context, memberID string) (string, error) {
	id, err := uuid.Parse(memberID)
	if err != nil {
		return "", fmt.Errorf("parse member id: %w", err)
	}
	raw, hash, err := authdomain.NewToken()
	if err != nil {
		return "", fmt.Errorf("new session token: %w", err)
	}
	now := s.clock.Now()
	if err := s.sessions.Create(ctx, hash, id, now, now.Add(SessionTTL)); err != nil {
		return "", fmt.Errorf("store session: %w", err)
	}
	return raw, nil
}

// CreateSessionFor starts a new session for a member whose identity the caller
// has already established, and returns the raw session token. It implements
// SessionCreator.
func (s *Service) CreateSessionFor(ctx context.Context, memberID string) (string, error) {
	return s.startSession(ctx, memberID)
}

// SignOut deletes the session. An unknown token is not an error.
func (s *Service) SignOut(ctx context.Context, rawSessionToken string) error {
	if err := s.sessions.Delete(ctx, authdomain.HashToken(rawSessionToken)); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

// Authenticate returns the member behind a live session, or
// ErrSessionNotFound. A session whose last extension is a day old is extended.
func (s *Service) Authenticate(ctx context.Context, rawSessionToken string) (member.Member, error) {
	hash := authdomain.HashToken(rawSessionToken)
	now := s.clock.Now()
	sess, err := s.sessions.ByHash(ctx, hash, now)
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
	lastExtended := sess.ExpiresAt.Add(-SessionTTL)
	if now.Sub(lastExtended) >= sessionRenewAfter {
		if err := s.sessions.Extend(ctx, hash, now.Add(SessionTTL)); err != nil {
			return member.Member{}, fmt.Errorf("extend session: %w", err)
		}
	}
	return m, nil
}
