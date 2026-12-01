package domain

import "unicode/utf8"

// Password length bounds in Unicode code points (NIST SP 800-63B).
const (
	minPasswordLen = 12
	maxPasswordLen = 128
)

// ValidatePassword enforces length only: no composition or repetition rules,
// and the value is never truncated.
func ValidatePassword(p string) error {
	n := utf8.RuneCountInString(p)
	if n < minPasswordLen || n > maxPasswordLen {
		return ErrWeakPassword
	}
	return nil
}
