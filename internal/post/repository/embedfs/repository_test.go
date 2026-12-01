package embedfs_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/s09z/go-members-blog/content"
	"github.com/s09z/go-members-blog/internal/post/domain"
	"github.com/s09z/go-members-blog/internal/post/repository/embedfs"
)

const hello = "---\ntitle: Hello\nslug: hello\ndate: 2026-11-30\naccess: public\n---\nFirst para.\n\nSECOND para.\n"

func fsWith(files map[string]string) fstest.MapFS {
	m := fstest.MapFS{}
	for name, body := range files {
		m["posts/"+name] = &fstest.MapFile{Data: []byte(body)}
	}
	return m
}

func TestLoad_ParsesFrontMatter(t *testing.T) {
	repo, err := embedfs.New(fsWith(map[string]string{"hello.md": hello}))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	p, err := repo.BySlug(context.Background(), "hello")
	if err != nil {
		t.Fatalf("BySlug: %v", err)
	}
	if p.Title != "Hello" || p.Access != domain.AccessPublic {
		t.Fatalf("got title=%q access=%q", p.Title, p.Access)
	}
	if !p.Date.Equal(time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("date = %v", p.Date)
	}
	if !strings.Contains(p.HTML, "<p>SECOND para.</p>") {
		t.Fatalf("HTML missing body: %q", p.HTML)
	}
}

func TestLoad_RejectsMissingAccess(t *testing.T) {
	bad := "---\ntitle: T\nslug: t\ndate: 2026-11-30\nacess: paid\n---\nBody\n" // typo: acess
	_, err := embedfs.New(fsWith(map[string]string{"typo.md": bad}))
	if err == nil {
		t.Fatal("a post without a valid access value must stop the app from starting")
	}
	if !strings.Contains(err.Error(), "typo.md") {
		t.Fatalf("error should name the file, got: %v", err)
	}
}

func TestLoad_RejectsUnknownAccess(t *testing.T) {
	bad := strings.Replace(hello, "access: public", "access: Paid", 1)
	if _, err := embedfs.New(fsWith(map[string]string{"x.md": bad})); err == nil {
		t.Fatal("unknown access value must be rejected")
	}
}

func TestLoad_RejectsMissingTitleOrDateOrSlug(t *testing.T) {
	for _, drop := range []string{"title: Hello\n", "slug: hello\n", "date: 2026-11-30\n"} {
		bad := strings.Replace(hello, drop, "", 1)
		if _, err := embedfs.New(fsWith(map[string]string{"x.md": bad})); err == nil {
			t.Errorf("missing %q must be rejected", strings.TrimSpace(drop))
		}
	}
}

func TestLoad_RejectsBadDateAndBadSlug(t *testing.T) {
	badDate := strings.Replace(hello, "2026-11-30", "30/11/2026", 1)
	if _, err := embedfs.New(fsWith(map[string]string{"x.md": badDate})); err == nil {
		t.Error("bad date must be rejected")
	}
	badSlug := strings.Replace(hello, "slug: hello", "slug: ../etc", 1)
	if _, err := embedfs.New(fsWith(map[string]string{"x.md": badSlug})); err == nil {
		t.Error("slug with path characters must be rejected")
	}
}

func TestLoad_RejectsDuplicateSlug(t *testing.T) {
	_, err := embedfs.New(fsWith(map[string]string{"a.md": hello, "b.md": hello}))
	if err == nil {
		t.Fatal("duplicate slug must be rejected")
	}
}

func TestLoad_ExcerptDefaultsToFirstParagraph(t *testing.T) {
	repo, err := embedfs.New(fsWith(map[string]string{"hello.md": "---\ntitle: T\nslug: t\ndate: 2026-11-30\naccess: paid\n---\nFirst para.\n\nSECRET second\n"}))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	p, _ := repo.BySlug(context.Background(), "t")
	if p.Excerpt != "First para." {
		t.Fatalf("Excerpt = %q, want %q", p.Excerpt, "First para.")
	}
}

func TestLoad_ExcerptFromFrontMatterWins(t *testing.T) {
	src := "---\ntitle: T\nslug: t\ndate: 2026-11-30\naccess: paid\nexcerpt: Custom teaser\n---\nFirst para.\n"
	repo, err := embedfs.New(fsWith(map[string]string{"t.md": src}))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	p, _ := repo.BySlug(context.Background(), "t")
	if p.Excerpt != "Custom teaser" {
		t.Fatalf("Excerpt = %q", p.Excerpt)
	}
}

func TestLoad_EscapesRawHTML(t *testing.T) {
	src := "---\ntitle: T\nslug: t\ndate: 2026-11-30\naccess: public\n---\nHi <script>alert(1)</script>\n\n<script>alert(2)</script>\n"
	repo, err := embedfs.New(fsWith(map[string]string{"t.md": src}))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	p, _ := repo.BySlug(context.Background(), "t")
	if strings.Contains(p.HTML, "<script>") {
		t.Fatalf("raw HTML must not reach the page: %q", p.HTML)
	}
}

func TestBySlug_NotFound(t *testing.T) {
	repo, err := embedfs.New(fsWith(map[string]string{"hello.md": hello}))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := repo.BySlug(context.Background(), "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestShippedPostsAreValid(t *testing.T) {
	repo, err := embedfs.New(content.Posts)
	if err != nil {
		t.Fatalf("shipped posts must load: %v", err)
	}
	all, _ := repo.All(context.Background())
	if len(all) < 3 {
		t.Fatalf("expected at least 3 sample posts, got %d", len(all))
	}
}

func TestLoad_RejectsDuplicateFrontMatterKeys(t *testing.T) {
	for name, body := range map[string]string{
		"paid-then-public": "---\ntitle: T\nslug: t\ndate: 2026-11-30\naccess: paid\naccess: public\n---\nBody\n",
		"public-then-paid": "---\ntitle: T\nslug: t\ndate: 2026-11-30\naccess: public\naccess: paid\n---\nBody\n",
	} {
		if _, err := embedfs.New(fsWith(map[string]string{name + ".md": body})); err == nil {
			t.Errorf("%s: a repeated front matter key must stop the app, not pick one silently", name)
		}
	}
}

func TestLoad_GatedPostMustStartWithParagraphOrSetExcerpt(t *testing.T) {
	head := "---\ntitle: T\nslug: t\ndate: 2026-11-30\naccess: paid\n"
	listFirst := "- SECRET list item\n\nLater paragraph SECRET2.\n"

	if _, err := embedfs.New(fsWith(map[string]string{"a.md": head + "---\n" + listFirst})); err == nil {
		t.Error("a gated post starting with a list and no explicit excerpt would leak a later paragraph as its teaser")
	}
	repo, err := embedfs.New(fsWith(map[string]string{"b.md": head + "excerpt: Safe teaser\n---\n" + listFirst}))
	if err != nil {
		t.Fatalf("an explicit excerpt makes it safe: %v", err)
	}
	p, _ := repo.BySlug(context.Background(), "t")
	if p.Excerpt != "Safe teaser" {
		t.Errorf("Excerpt = %q", p.Excerpt)
	}
	public := strings.Replace(head, "access: paid", "access: public", 1)
	if _, err := embedfs.New(fsWith(map[string]string{"c.md": public + "---\n" + listFirst})); err != nil {
		t.Errorf("public posts are not gated; list-first is fine: %v", err)
	}
}
