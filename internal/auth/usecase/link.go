package usecase

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	member "github.com/s09z/go-members-blog/internal/member/domain"
)

// LinkOAuth returns the member a provider profile signs in as, linking or
// creating one when needed. All reads and writes share one transaction.
//
// An already linked provider account wins, whatever its email is now. Otherwise
// only a verified email counts (else ErrOAuthNoVerifiedEmail), and an
// existing member is linked only if they verified that address themselves (else
// ErrOAuthEmailUnverified): the provider proves who owns the mailbox, not who
// set that account's password.
func (s *OAuthService) LinkOAuth(ctx context.Context, profile ProviderProfile) (member.Member, error) {
	if profile.Provider == "" || profile.ProviderUserID == "" {
		return member.Member{}, errors.New("link oauth account: empty provider or provider user id")
	}
	var linked member.Member
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		linked, err = s.linkOAuth(ctx, profile)
		return err
	})
	if err != nil {
		return member.Member{}, fmt.Errorf("link oauth account: %w", err)
	}
	return linked, nil
}

// linkOAuth holds LinkOAuth's decisions; it must run inside a transaction.
func (s *OAuthService) linkOAuth(ctx context.Context, profile ProviderProfile) (member.Member, error) {
	id, err := s.accounts.MemberID(ctx, profile.Provider, profile.ProviderUserID)
	if err == nil {
		m, err := s.members.ByID(ctx, id)
		if err != nil {
			return member.Member{}, fmt.Errorf("load linked member: %w", err)
		}
		return m, nil
	}
	if !errors.Is(err, authdomain.ErrOAuthAccountNotFound) {
		return member.Member{}, fmt.Errorf("look up oauth account: %w", err)
	}

	if !profile.EmailVerified || profile.Email == "" {
		return member.Member{}, authdomain.ErrOAuthNoVerifiedEmail
	}
	email, err := member.NormalizeEmail(profile.Email)
	if err != nil {
		return member.Member{}, fmt.Errorf("normalize provider email: %w", err)
	}

	m, err := s.members.ByEmail(ctx, email)
	switch {
	case errors.Is(err, member.ErrMemberNotFound):
		if m, err = s.createVerifiedMember(ctx, email); err != nil {
			return member.Member{}, err
		}
	case err != nil:
		return member.Member{}, fmt.Errorf("load member: %w", err)
	case !m.IsVerified():
		return member.Member{}, authdomain.ErrOAuthEmailUnverified
	}

	memberID, err := uuid.Parse(m.ID)
	if err != nil {
		return member.Member{}, fmt.Errorf("parse member id: %w", err)
	}
	if err := s.accounts.Create(ctx, memberID, profile.Provider, profile.ProviderUserID); err != nil {
		return member.Member{}, fmt.Errorf("create oauth account: %w", err)
	}
	return m, nil
}

// createVerifiedMember stores a password-less member whose email the provider
// has verified.
func (s *OAuthService) createVerifiedMember(ctx context.Context, email string) (member.Member, error) {
	id := uuid.New()
	m := member.Member{ID: id.String(), Email: email, Tier: member.TierFree}
	if err := s.members.Create(ctx, m); err != nil {
		return member.Member{}, fmt.Errorf("create member: %w", err)
	}
	// Create does not store the verification time, so it is set separately.
	now := s.clock.Now()
	if err := s.members.MarkVerified(ctx, id, now); err != nil {
		return member.Member{}, fmt.Errorf("mark member verified: %w", err)
	}
	m.EmailVerifiedAt = &now
	return m, nil
}
