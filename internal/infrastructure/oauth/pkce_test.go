package oauth_test

import (
	"encoding/base64"
	"regexp"
	"testing"

	"github.com/s09z/go-members-blog/internal/infrastructure/oauth"
)

func TestChallenge_RFC7636Vector(t *testing.T) {
	got := oauth.Challenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")
	want := "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	if got != want {
		t.Fatalf("Challenge = %q, want %q", got, want)
	}
}

func TestNewState(t *testing.T) {
	a, err := oauth.NewState()
	if err != nil {
		t.Fatalf("NewState: %v", err)
	}
	b, err := oauth.NewState()
	if err != nil {
		t.Fatalf("NewState: %v", err)
	}
	if a == b {
		t.Fatal("two states are equal")
	}
	raw, err := base64.RawURLEncoding.DecodeString(a)
	if err != nil || len(raw) != 32 {
		t.Fatalf("state decodes to %d bytes, err %v; want 32", len(raw), err)
	}
}

func TestNewVerifier(t *testing.T) {
	v, err := oauth.NewVerifier()
	if err != nil {
		t.Fatalf("NewVerifier: %v", err)
	}
	if len(v) != 43 {
		t.Errorf("len = %d, want 43", len(v))
	}
	if !regexp.MustCompile(`^[A-Za-z0-9._~-]+$`).MatchString(v) {
		t.Errorf("verifier %q outside the unreserved set", v)
	}
	w, _ := oauth.NewVerifier()
	if v == w {
		t.Fatal("two verifiers are equal")
	}
}
