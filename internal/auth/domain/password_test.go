package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/s09z/go-members-blog/internal/auth/domain"
)

func TestValidatePassword_Length(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		wantErr bool
	}{
		{"11 chars", strings.Repeat("a", 11), true},
		{"12 chars", strings.Repeat("a", 12), false}, // no repetition rule
		{"128 chars", strings.Repeat("a", 128), false},
		{"129 chars", strings.Repeat("a", 129), true},
		{"empty", "", true},
		{"12 code points, multibyte", strings.Repeat("é", 12), false},
		{"128 code points, multibyte", strings.Repeat("日", 128), false},
		{"129 code points, multibyte", strings.Repeat("日", 129), true},
		{"11 code points, multibyte", strings.Repeat("日", 11), true},
		{"spaces only, no composition rule", strings.Repeat(" ", 12), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := domain.ValidatePassword(tc.in)
			if tc.wantErr && !errors.Is(err, domain.ErrWeakPassword) {
				t.Fatalf("err = %v, want ErrWeakPassword", err)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("err = %v, want nil", err)
			}
		})
	}
}
