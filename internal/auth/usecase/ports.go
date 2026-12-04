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
	// SessionTTL is the longest life of a session: using it does not extend it.
	SessionTTL = 15 * time.Minute
	// RefreshTTL is the longest a sign-in lasts. It runs from the sign-in:
	// renewals pass its end on to the tokens they issue, and no session outlives
	// it.
	RefreshTTL = 30 * 24 * time.Hour
	// ReuseGrace is how long after its latest rotation a refresh token still
	// renews a session, for requests the browser sent at the same moment. Later
	// use is a lost response or theft; Refresh tells them apart.
	ReuseGrace = 10 * time.Second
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
	// Lock makes transactions that lock the same member run one after another,
	// until each ends.
	Lock(ctx context.Context, id uuid.UUID) error
}

// OAuthAccountRepository stores which member each provider account signs in as.
type OAuthAccountRepository interface {
	// MemberID returns authdomain.ErrOAuthAccountNotFound for an unlinked account.
	MemberID(ctx context.Context, provider, providerUserID string) (uuid.UUID, error)
	Create(ctx context.Context, memberID uuid.UUID, provider, providerUserID string) error
}

// SessionCreator signs in a member who has already proved who they are, and
// returns the raw tokens for the cookies.
type SessionCreator interface {
	CreateSessionFor(ctx context.Context, memberID string) (Tokens, error)
}

// SessionRepository stores sessions by token hash.
type SessionRepository interface {
	Create(ctx context.Context, tokenHash []byte, memberID, familyID uuid.UUID, createdAt, expiresAt time.Time) error
	ByHash(ctx context.Context, hash []byte, now time.Time) (authdomain.Session, error)
	Delete(ctx context.Context, hash []byte) error
	DeleteFamily(ctx context.Context, memberID, familyID uuid.UUID) error
	DeleteAllForMember(ctx context.Context, memberID uuid.UUID) error
}

// RefreshTokenRepository stores refresh tokens by hash.
type RefreshTokenRepository interface {
	Create(ctx context.Context, t authdomain.RefreshToken) error
	// ByHash returns a token in any state, or authdomain.ErrSessionNotFound.
	ByHash(ctx context.Context, hash []byte) (authdomain.RefreshToken, error)
	// MarkUsed records the first use of an unused, unexpired token; for any
	// other it returns authdomain.ErrSessionNotFound.
	MarkUsed(ctx context.Context, hash []byte, at time.Time) error
	// SetSuccessor records which token replaced a used one, and moves its time
	// of use to at; for a token that is unused or superseded it returns
	// authdomain.ErrSessionNotFound.
	SetSuccessor(ctx context.Context, hash, successor []byte, at time.Time) error
	// Supersede marks an unused token as replaced without having been presented;
	// for a token that is used or already superseded it returns
	// authdomain.ErrSessionNotFound.
	Supersede(ctx context.Context, hash []byte, at time.Time) error
	DeleteFamily(ctx context.Context, familyID uuid.UUID) error
	DeleteAllForMember(ctx context.Context, memberID uuid.UUID) error
}

// TokenRepository stores single-use email tokens by hash.
type TokenRepository interface {
	Create(ctx context.Context, t authdomain.EmailToken) error
	ByHash(ctx context.Context, hash []byte, purpose authdomain.Purpose, now time.Time) (authdomain.EmailToken, error)
	MarkUsed(ctx context.Context, hash []byte, at time.Time) error
	DeleteForMember(ctx context.Context, memberID uuid.UUID, purpose authdomain.Purpose) error
}
