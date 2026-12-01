package delivery

import (
	"context"

	memberdomain "github.com/s09z/go-members-blog/internal/member/domain"
)

type viewerKey struct{}

// WithViewer returns a context carrying the signed-in member.
func WithViewer(ctx context.Context, m *memberdomain.Member) context.Context {
	return context.WithValue(ctx, viewerKey{}, m)
}

// ViewerFrom returns the signed-in member, or nil for an anonymous visitor.
func ViewerFrom(ctx context.Context) *memberdomain.Member {
	m, _ := ctx.Value(viewerKey{}).(*memberdomain.Member)
	return m
}
