// Package usecase holds the authentication application services and the ports
// they need. It never imports adapters; cmd/* wires them together.
package usecase

import (
	"context"
	"time"

	"github.com/google/uuid"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	member "github.com/s09z/go-members-blog/internal/member/domain"
)

// Lifetimes of the credentials the service issues.
const (
	VerifyTokenTTL = 24 * time.Hour
	ResetTokenTTL  = 30 * time.Minute
	SessionTTL     = 30 * 24 * time.Hour

	// sessionRenewAfter is how old the last extension must be before a
	// session is extended again, so reads do not write on every request.
	sessionRenewAfter = 24 * time.Hour
)

// PasswordHasher hashes and verifies passwords.
type PasswordHasher interface {
	Hash(password string) (string, error)
	Verify(password, encoded string) (bool, error)
}

// BreachChecker reports whether a password appears in a known breach.
type BreachChecker interface {
	IsBreached(ctx context.Context, password string) (bool, error)
}

// Message is a plain-text email.
type Message struct {
	To       string
	Subject  string
	TextBody string
}

// Mailer sends email.
type Mailer interface {
	Send(ctx context.Context, m Message) error
}

// Clock reports the current time.
type Clock interface {
	Now() time.Time
}

// TxRunner runs fn in one database transaction.
type TxRunner interface {
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
}

// MemberRepository stores members.
type MemberRepository interface {
	Create(ctx context.Context, m member.Member) error
	ByEmail(ctx context.Context, email string) (member.Member, error)
	ByID(ctx context.Context, id uuid.UUID) (member.Member, error)
	MarkVerified(ctx context.Context, id uuid.UUID, at time.Time) error
	SetPasswordHash(ctx context.Context, id uuid.UUID, hash string) error
}

// OAuthAccountRepository stores which member each provider account signs in as.
type OAuthAccountRepository interface {
	// MemberID returns authdomain.ErrOAuthAccountNotFound for an unlinked account.
	MemberID(ctx context.Context, provider, providerUserID string) (uuid.UUID, error)
	Create(ctx context.Context, memberID uuid.UUID, provider, providerUserID string) error
}

// SessionCreator starts a session for a member who has already proved who they
// are, and returns the raw session token for the cookie.
type SessionCreator interface {
	CreateSessionFor(ctx context.Context, memberID string) (rawToken string, err error)
}

// SessionRepository stores sessions by token hash.
type SessionRepository interface {
	Create(ctx context.Context, tokenHash []byte, memberID uuid.UUID, createdAt, expiresAt time.Time) error
	ByHash(ctx context.Context, hash []byte, now time.Time) (authdomain.Session, error)
	Extend(ctx context.Context, hash []byte, expiresAt time.Time) error
	Delete(ctx context.Context, hash []byte) error
	DeleteAllForMember(ctx context.Context, memberID uuid.UUID) error
}

// TokenRepository stores single-use email tokens by hash.
type TokenRepository interface {
	Create(ctx context.Context, t authdomain.EmailToken) error
	ByHash(ctx context.Context, hash []byte, purpose authdomain.Purpose, now time.Time) (authdomain.EmailToken, error)
	MarkUsed(ctx context.Context, hash []byte, at time.Time) error
	DeleteForMember(ctx context.Context, memberID uuid.UUID, purpose authdomain.Purpose) error
}
