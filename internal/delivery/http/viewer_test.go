package delivery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/s09z/go-members-blog/internal/auth/usecase"
	"github.com/s09z/go-members-blog/internal/delivery/http/middleware"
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

func TestViewer_FromSessionMiddleware(t *testing.T) {
	var got *memberdomain.Member
	h := middleware.Session(stubAuth{})(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = ViewerFrom(r.Context())
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: middleware.SessionCookie, Value: "t"})
	h.ServeHTTP(httptest.NewRecorder(), req)
	if got == nil || got.ID != "42" {
		t.Fatalf("ViewerFrom = %v, want member 42", got)
	}
}

type stubAuth struct{}

func (stubAuth) Authenticate(context.Context, string) (memberdomain.Member, error) {
	return memberdomain.Member{ID: "42"}, nil
}

func (stubAuth) Refresh(context.Context, string) (usecase.Renewal, error) {
	return usecase.Renewal{}, nil
}
