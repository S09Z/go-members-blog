package domain_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"testing"

	"github.com/s09z/go-members-blog/internal/auth/domain"
)

func TestNewToken_HashMatches(t *testing.T) {
	raw, hash, err := domain.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	if len(hash) != sha256.Size {
		t.Fatalf("hash len = %d, want 32", len(hash))
	}
	if !bytes.Equal(hash, domain.HashToken(raw)) {
		t.Fatal("HashToken(raw) != returned hash")
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || len(b) != 32 {
		t.Fatalf("raw must be base64url of 32 bytes, got len %d err %v", len(b), err)
	}
	sum := sha256.Sum256([]byte(raw))
	if !bytes.Equal(hash, sum[:]) {
		t.Fatal("hash is not SHA-256 of the raw string")
	}
}

func TestNewToken_Unique(t *testing.T) {
	a, _, _ := domain.NewToken()
	b, _, _ := domain.NewToken()
	if a == b {
		t.Fatal("two tokens must differ")
	}
}
