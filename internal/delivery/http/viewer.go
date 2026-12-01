package delivery

import (
	"context"

	"github.com/s09z/go-members-blog/internal/delivery/http/middleware"
	memberdomain "github.com/s09z/go-members-blog/internal/member/domain"
)

type viewerKey struct{}

// WithViewer returns a context carrying the signed-in member.
func WithViewer(ctx context.Context, m *memberdomain.Member) context.Context {
	return context.WithValue(ctx, viewerKey{}, m)
}

// ViewerFrom returns the signed-in member, or nil for an anonymous visitor.
// An explicit WithViewer wins; otherwise the member loaded by the Session
// middleware is used.
func ViewerFrom(ctx context.Context) *memberdomain.Member {
	if m, _ := ctx.Value(viewerKey{}).(*memberdomain.Member); m != nil {
		return m
	}
	return middleware.MemberFrom(ctx)
}
