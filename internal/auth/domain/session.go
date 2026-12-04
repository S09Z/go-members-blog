package domain

import "time"

// Session is a signed-in browser session. Only the SHA-256 hash of the cookie
// value is ever stored.
type Session struct {
	TokenHash []byte
	MemberID  string
	// FamilyID names the sign-in the session belongs to. It is empty for a
	// session issued before families existed.
	FamilyID  string
	ExpiresAt time.Time
	CreatedAt time.Time
}

// RefreshToken renews a session once. Every token descended from one sign-in
// shares its FamilyID, and is revoked together with it. Only the hash is stored.
type RefreshToken struct {
	TokenHash []byte
	FamilyID  string
	MemberID  string
	ExpiresAt time.Time
	CreatedAt time.Time
	UsedAt    *time.Time // the latest rotation
	// SuccessorHash names the token that last replaced this one. It is empty for
	// an unused token, and for one used before successors were recorded.
	SuccessorHash []byte
	// SupersededAt is set when the token was replaced without ever being
	// presented. Presenting it afterwards is evidence of theft.
	SupersededAt *time.Time
}

// Purpose says what an email token may be used for.
type Purpose string

// Purposes an email token can have.
const (
	PurposeVerify Purpose = "verify"
	PurposeReset  Purpose = "reset"
)

// EmailToken is a single-use token mailed to a member. Only its hash is stored.
type EmailToken struct {
	TokenHash []byte
	MemberID  string
	Purpose   Purpose
	ExpiresAt time.Time
	UsedAt    *time.Time
}
