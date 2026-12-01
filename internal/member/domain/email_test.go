package domain_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/s09z/go-members-blog/internal/member/domain"
)

func TestNormalizeEmail(t *testing.T) {
	long := strings.Repeat("a", 242) + "@example.com" // 254 chars
	tests := []struct {
		name    string
		in      string
		want    string
		wantErr bool
	}{
		{"trims and lowercases", " Alice@Example.COM ", "alice@example.com", false},
		{"no at sign", "no-at-sign", "", true},
		{"empty", "", "", true},
		{"whitespace only", "   ", "", true},
		{"two at signs", "a@b@c.com", "", true},
		{"empty local part", "@example.com", "", true},
		{"empty domain", "alice@", "", true},
		{"254 chars ok", long, long, false},
		{"255 chars rejected", "a" + long, "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := domain.NormalizeEmail(tc.in)
			if tc.wantErr {
				if !errors.Is(err, domain.ErrInvalidEmail) {
					t.Fatalf("err = %v, want ErrInvalidEmail", err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("got (%q, %v), want (%q, nil)", got, err, tc.want)
			}
		})
	}
}

func TestMember_IsVerified(t *testing.T) {
	now := time.Now()
	if (&domain.Member{}).IsVerified() {
		t.Error("member without EmailVerifiedAt must not be verified")
	}
	if !(&domain.Member{EmailVerifiedAt: &now}).IsVerified() {
		t.Error("member with EmailVerifiedAt must be verified")
	}
}
