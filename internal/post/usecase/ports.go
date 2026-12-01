// Package usecase holds the post application services and the ports they need.
package usecase

import (
	"context"

	"github.com/s09z/go-member-blog-app/internal/post/domain"
)

// Repository is where posts come from.
type Repository interface {
	All(ctx context.Context) ([]domain.Post, error)
	// BySlug returns domain.ErrNotFound when no post has the slug.
	BySlug(ctx context.Context, slug string) (domain.Post, error)
}
