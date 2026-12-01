package domain

import "strings"

const maxEmailLen = 254

// NormalizeEmail trims and lowercases an address and checks its basic shape:
// exactly one "@" with a non-empty local part and domain, at most 254 bytes.
// Real ownership is proven by the verification email, not by parsing.
func NormalizeEmail(raw string) (string, error) {
	e := strings.ToLower(strings.TrimSpace(raw))
	if len(e) > maxEmailLen || strings.Count(e, "@") != 1 {
		return "", ErrInvalidEmail
	}
	local, host, _ := strings.Cut(e, "@")
	if local == "" || host == "" {
		return "", ErrInvalidEmail
	}
	return e, nil
}
