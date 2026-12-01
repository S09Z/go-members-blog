package hasher_test

import (
	"strings"
	"testing"

	"github.com/s09z/go-members-blog/internal/infrastructure/hasher"
)

func TestArgon2_RoundTrip(t *testing.T) {
	h := hasher.Argon2id{}
	enc, err := h.Hash("correct horse battery staple")
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}
	if !strings.HasPrefix(enc, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("unexpected encoding prefix: %s", enc)
	}
	ok, err := h.Verify("correct horse battery staple", enc)
	if err != nil || !ok {
		t.Fatalf("Verify correct = %v, %v; want true, nil", ok, err)
	}
	ok, err = h.Verify("wrong", enc)
	if err != nil || ok {
		t.Fatalf("Verify wrong = %v, %v; want false, nil", ok, err)
	}
}

func TestArgon2_UniqueSalt(t *testing.T) {
	h := hasher.Argon2id{}
	a, _ := h.Hash("same password")
	b, _ := h.Hash("same password")
	if a == b {
		t.Fatal("two hashes of the same password are identical; salt not random")
	}
}

func TestArgon2_VerifyMalformed(t *testing.T) {
	h := hasher.Argon2id{}
	for _, enc := range []string{
		"",
		"plaintext",
		"$argon2i$v=19$m=19456,t=2,p=1$c2FsdA$a2V5",
		"$argon2id$v=18$m=19456,t=2,p=1$c2FsdA$a2V5",
		"$argon2id$v=19$m=x,t=2,p=1$c2FsdA$a2V5",
		"$argon2id$v=19$m=19456,t=2,p=1$!!!$a2V5",
		"$argon2id$v=19$m=19456,t=2,p=1$c2FsdA$!!!",
	} {
		ok, err := h.Verify("pw", enc)
		if err == nil || ok {
			t.Errorf("Verify(%q) = %v, %v; want false, error", enc, ok, err)
		}
	}
}
