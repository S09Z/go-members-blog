// Package github holds the hand-written GitHub OAuth adapter pieces: PKCE and
// state primitives (RFC 7636, RFC 9700).
package github

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
)

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("read random bytes: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// NewState returns a random OAuth state value (32 bytes, base64url).
func NewState() (string, error) { return randomToken() }

// NewVerifier returns a random PKCE code verifier (43 unreserved characters).
func NewVerifier() (string, error) { return randomToken() }

// Challenge returns the S256 PKCE code challenge for a verifier.
func Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
