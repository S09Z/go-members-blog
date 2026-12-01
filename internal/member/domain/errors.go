package domain

import "errors"

var (
	// ErrInvalidEmail means the address is not acceptable after normalization.
	ErrInvalidEmail = errors.New("invalid email")
	// ErrEmailTaken means another member already uses the address.
	ErrEmailTaken = errors.New("email already registered")
	// ErrMemberNotFound means no member matches the lookup.
	ErrMemberNotFound = errors.New("member not found")
)
