package domain

import "time"

// Session is a signed-in browser session. Only the SHA-256 hash of the cookie
// value is ever stored.
type Session struct {
	TokenHash []byte
	MemberID  string
	ExpiresAt time.Time
	CreatedAt time.Time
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
