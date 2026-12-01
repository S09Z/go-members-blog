package domain_test

import (
	"testing"

	memberdomain "github.com/s09z/go-member-blog-app/internal/member/domain"
	"github.com/s09z/go-member-blog-app/internal/post/domain"
)

func TestCanBeReadBy(t *testing.T) {
	free := &memberdomain.Member{ID: 1, Tier: memberdomain.TierFree}
	paid := &memberdomain.Member{ID: 2, Tier: memberdomain.TierPaid}

	tests := []struct {
		name   string
		access domain.Access
		viewer *memberdomain.Member
		want   bool
	}{
		{"public anonymous", domain.AccessPublic, nil, true},
		{"members anonymous", domain.AccessMembers, nil, false},
		{"members free", domain.AccessMembers, free, true},
		{"paid free", domain.AccessPaid, free, false},
		{"paid paid", domain.AccessPaid, paid, true},
		{"paid anonymous", domain.AccessPaid, nil, false},
		{"unknown access fails closed", domain.Access("secret"), paid, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := domain.Post{Access: tc.access}
			if got := p.CanBeReadBy(tc.viewer); got != tc.want {
				t.Fatalf("CanBeReadBy = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestParseAccess_RejectsUnknown(t *testing.T) {
	for _, in := range []string{"Paid", "", "premium", " public"} {
		if _, err := domain.ParseAccess(in); err == nil {
			t.Errorf("ParseAccess(%q) = nil error, want error", in)
		}
	}
	for _, in := range []string{"public", "members", "paid"} {
		if _, err := domain.ParseAccess(in); err != nil {
			t.Errorf("ParseAccess(%q): %v", in, err)
		}
	}
}
