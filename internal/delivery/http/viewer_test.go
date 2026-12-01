package delivery

import (
	"context"
	"testing"

	memberdomain "github.com/s09z/go-members-blog/internal/member/domain"
)

func TestViewer_AnonymousByDefault(t *testing.T) {
	if got := ViewerFrom(context.Background()); got != nil {
		t.Fatalf("ViewerFrom = %v, want nil", got)
	}
}

func TestViewer_RoundTrip(t *testing.T) {
	m := &memberdomain.Member{ID: "7"}
	if got := ViewerFrom(WithViewer(context.Background(), m)); got != m {
		t.Fatalf("ViewerFrom = %v, want %v", got, m)
	}
}
