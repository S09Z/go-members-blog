package usecase

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	member "github.com/s09z/go-members-blog/internal/member/domain"
)

// Service implements email + password authentication.
type Service struct {
	members  MemberRepository
	sessions SessionRepository
	refresh  RefreshTokenRepository
	tokens   TokenRepository
	hasher   PasswordHasher
	breach   BreachChecker
	mailer   Mailer
	clock    Clock
	tx       TxRunner
	baseURL  string
	log      *slog.Logger

	// dummyHash is verified against when the email is unknown, so sign-in
	// costs the same either way.
	dummyHash string
}

// NewService builds a Service. baseURL (from config, never a request host) is
// used for links in emails. It fails only if the dummy hash cannot be made.
func NewService(members MemberRepository, sessions SessionRepository, refresh RefreshTokenRepository,
	tokens TokenRepository, hasher PasswordHasher, breach BreachChecker, mailer Mailer, clock Clock, tx TxRunner,
	baseURL string,
) (*Service, error) {
	dummy, err := hasher.Hash("dummy password, never matches a member")
	if err != nil {
		return nil, fmt.Errorf("hash dummy password: %w", err)
	}
	return &Service{
		members: members, sessions: sessions, refresh: refresh, tokens: tokens, hasher: hasher,
		breach: breach, mailer: mailer, clock: clock, tx: tx,
		baseURL: strings.TrimRight(baseURL, "/"), log: slog.Default(), dummyHash: dummy,
	}, nil
}

// checkPassword applies the length policy and the breach check. A breach
// service that cannot be reached must not block sign-up, so it fails open.
func (s *Service) checkPassword(ctx context.Context, password string) error {
	if err := authdomain.ValidatePassword(password); err != nil {
		return err
	}
	breached, err := s.breach.IsBreached(ctx, password)
	if err != nil {
		s.log.WarnContext(ctx, "breach check unavailable; allowing password", "error", err)
		return nil
	}
	if breached {
		return authdomain.ErrBreachedPassword
	}
	return nil
}

// SignUp registers a member and mails a verification link. A duplicate email
// returns nil and mails "you already have an account" instead, so the response
// does not reveal whether the address is registered.
func (s *Service) SignUp(ctx context.Context, email, password string) error {
	email, err := member.NormalizeEmail(email)
	if err != nil {
		return err
	}
	if err := s.checkPassword(ctx, password); err != nil {
		return err
	}
	hash, err := s.hasher.Hash(password)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	m := member.Member{
		ID:           uuid.NewString(),
		Email:        email,
		PasswordHash: hash,
		Tier:         member.TierFree,
	}
	err = s.members.Create(ctx, m)
	if errors.Is(err, member.ErrEmailTaken) {
		return s.send(ctx, email, "You already have an account",
			"Someone tried to sign up with this address, but you already have an account.\n"+
				"Sign in: "+s.baseURL+"/signin\nForgot your password? "+s.baseURL+"/reset\n")
	}
	if err != nil {
		return fmt.Errorf("create member: %w", err)
	}
	return s.sendVerification(ctx, m)
}

// sendVerification issues a verify token for m and mails the link.
func (s *Service) sendVerification(ctx context.Context, m member.Member) error {
	raw, err := s.issueToken(ctx, m.ID, authdomain.PurposeVerify, VerifyTokenTTL)
	if err != nil {
		return err
	}
	return s.send(ctx, m.Email, "Verify your email",
		"Confirm your email address:\n"+s.baseURL+"/verify?token="+url.QueryEscape(raw)+"\n"+
			"The link works once and expires in 24 hours.\n")
}

// issueToken stores a new email token and returns its raw value.
func (s *Service) issueToken(ctx context.Context, memberID string, p authdomain.Purpose, ttl time.Duration) (string, error) {
	raw, hash, err := authdomain.NewToken()
	if err != nil {
		return "", fmt.Errorf("new token: %w", err)
	}
	err = s.tokens.Create(ctx, authdomain.EmailToken{
		TokenHash: hash, MemberID: memberID, Purpose: p, ExpiresAt: s.clock.Now().Add(ttl),
	})
	if err != nil {
		return "", fmt.Errorf("store token: %w", err)
	}
	return raw, nil
}

func (s *Service) send(ctx context.Context, to, subject, body string) error {
	if err := s.mailer.Send(ctx, Message{To: to, Subject: subject, TextBody: body}); err != nil {
		return fmt.Errorf("send mail: %w", err)
	}
	return nil
}
