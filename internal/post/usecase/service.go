package usecase

import (
	"context"
	"fmt"
	"sort"

	memberdomain "github.com/s09z/go-member-blog-app/internal/member/domain"
	"github.com/s09z/go-member-blog-app/internal/post/domain"
)

// PostView is a post as a particular viewer may see it. When Full is false the
// body has been removed: callers can only show the excerpt.
type PostView struct {
	Post domain.Post
	Full bool
}

// Service implements the post use cases.
type Service struct {
	repo Repository
}

// NewService returns a Service reading from r.
func NewService(r Repository) *Service { return &Service{repo: r} }

// List returns every post, newest first.
func (s *Service) List(ctx context.Context) ([]domain.Post, error) {
	all, err := s.repo.All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list posts: %w", err)
	}
	out := append([]domain.Post(nil), all...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date.After(out[j].Date) })
	return out, nil
}

// Read returns the post for slug as viewer (nil = anonymous) may see it. The
// body is stripped server-side when the viewer may not read it in full.
func (s *Service) Read(ctx context.Context, slug string, viewer *memberdomain.Member) (PostView, error) {
	p, err := s.repo.BySlug(ctx, slug)
	if err != nil {
		return PostView{}, fmt.Errorf("read post %q: %w", slug, err)
	}
	if p.CanBeReadBy(viewer) {
		return PostView{Post: p, Full: true}, nil
	}
	p.HTML = ""
	return PostView{Post: p, Full: false}, nil
}
