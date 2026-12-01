package usecase_test

import (
	"context"
	"testing"
	"time"

	memberdomain "github.com/s09z/go-member-blog-app/internal/member/domain"
	"github.com/s09z/go-member-blog-app/internal/post/domain"
	"github.com/s09z/go-member-blog-app/internal/post/usecase"
)

type fakeRepo struct{ posts []domain.Post }

func (f fakeRepo) All(context.Context) ([]domain.Post, error) { return f.posts, nil }

func (f fakeRepo) BySlug(_ context.Context, slug string) (domain.Post, error) {
	for _, p := range f.posts {
		if p.Slug == slug {
			return p, nil
		}
	}
	return domain.Post{}, domain.ErrNotFound
}

func day(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC) }

func paidPost() domain.Post {
	return domain.Post{Slug: "p", Title: "P", Excerpt: "Teaser.", HTML: "<p>Teaser.</p><p>SECRET</p>", Date: day(3), Access: domain.AccessPaid}
}

func TestList_NewestFirst(t *testing.T) {
	svc := usecase.NewService(fakeRepo{posts: []domain.Post{
		{Slug: "old", Date: day(1)}, {Slug: "new", Date: day(9)}, {Slug: "mid", Date: day(5)},
	}})
	got, err := svc.List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	want := []string{"new", "mid", "old"}
	for i, w := range want {
		if got[i].Slug != w {
			t.Fatalf("order = %v, want %v", []string{got[0].Slug, got[1].Slug, got[2].Slug}, want)
		}
	}
}

func TestReadPost_PaidAnonymousIsExcerptOnly(t *testing.T) {
	svc := usecase.NewService(fakeRepo{posts: []domain.Post{paidPost()}})
	v, err := svc.Read(context.Background(), "p", nil)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if v.Full {
		t.Fatal("anonymous viewer must not get the full post")
	}
	if v.Post.HTML != "" {
		t.Fatalf("gated view must not carry the body, got %q", v.Post.HTML)
	}
	if v.Post.Excerpt != "Teaser." {
		t.Fatalf("excerpt = %q", v.Post.Excerpt)
	}
}

func TestReadPost_PaidMemberIsFull(t *testing.T) {
	svc := usecase.NewService(fakeRepo{posts: []domain.Post{paidPost()}})
	paid := &memberdomain.Member{Tier: memberdomain.TierPaid}
	v, err := svc.Read(context.Background(), "p", paid)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if !v.Full || v.Post.HTML == "" {
		t.Fatalf("paid member should get the full post, got Full=%v", v.Full)
	}
}

func TestReadPost_NotFound(t *testing.T) {
	svc := usecase.NewService(fakeRepo{})
	if _, err := svc.Read(context.Background(), "nope", nil); err == nil {
		t.Fatal("expected ErrNotFound")
	}
}
