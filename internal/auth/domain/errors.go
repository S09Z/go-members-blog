// Package domain holds the pure rules for password and token handling.
package domain

import "errors"

var (
	// ErrWeakPassword means the password breaks the length policy.
	ErrWeakPassword = errors.New("password does not meet policy")
	// ErrTokenInvalid means no token matches the presented value.
	ErrTokenInvalid = errors.New("token invalid")
	// ErrTokenExpired means the token is past its expiry.
	ErrTokenExpired = errors.New("token expired")
	// ErrTokenUsed means the token was already consumed.
	ErrTokenUsed = errors.New("token already used")
	// ErrSessionNotFound means no live session matches the presented hash.
	ErrSessionNotFound = errors.New("session not found")
	// ErrInvalidCredentials is the single answer for unknown email and wrong password.
	ErrInvalidCredentials = errors.New("invalid credentials")
	// ErrOAuthCallback means an OAuth callback does not belong to a sign-in this
	// browser started (state mismatch) or carries no code.
	ErrOAuthCallback = errors.New("oauth callback rejected")
	// ErrOAuthAccountNotFound means no member is linked to the provider account.
	ErrOAuthAccountNotFound = errors.New("oauth account not found")
	// ErrOAuthNoVerifiedEmail means the provider account has no verified primary
	// email, so it cannot link to or create a member.
	ErrOAuthNoVerifiedEmail = errors.New("oauth account has no verified email")
	// ErrOAuthEmailUnverified means a member already uses the provider's email but
	// never verified it, so the provider account is not linked to them.
	ErrOAuthEmailUnverified = errors.New("member email is not verified")
)

// ErrBreachedPassword means the password appears in a known breach corpus.
var ErrBreachedPassword = errors.New("password found in a data breach")
