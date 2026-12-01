// Package embedfs loads posts from Markdown files in an fs.FS (go:embed in
// production). Everything is parsed and validated once at startup, so a
// malformed post stops the app instead of being published wrongly.
package embedfs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"strings"
	"time"

	"github.com/yuin/goldmark"
	meta "github.com/yuin/goldmark-meta"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"gopkg.in/yaml.v3"

	"github.com/s09z/go-members-blog/internal/post/domain"
)

var slugPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Repository serves posts parsed from Markdown files.
type Repository struct {
	posts  []domain.Post
	bySlug map[string]domain.Post
}

// New parses every posts/*.md in fsys. It fails on a bad file: missing or
// invalid front matter, unknown access, bad slug or date, or a duplicate slug.
func New(fsys fs.FS) (*Repository, error) {
	files, err := fs.Glob(fsys, "posts/*.md")
	if err != nil {
		return nil, fmt.Errorf("list posts: %w", err)
	}
	md := goldmark.New(goldmark.WithExtensions(meta.Meta)) // no html.WithUnsafe: raw HTML is not rendered

	r := &Repository{bySlug: map[string]domain.Post{}}
	for _, name := range files {
		src, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", name, err)
		}
		p, err := parse(md, src)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if _, dup := r.bySlug[p.Slug]; dup {
			return nil, fmt.Errorf("%s: duplicate slug %q", name, p.Slug)
		}
		r.bySlug[p.Slug] = p
		r.posts = append(r.posts, p)
	}
	return r, nil
}

// All returns every post (unsorted).
func (r *Repository) All(context.Context) ([]domain.Post, error) {
	return append([]domain.Post(nil), r.posts...), nil
}

// BySlug returns the post or domain.ErrNotFound.
func (r *Repository) BySlug(_ context.Context, slug string) (domain.Post, error) {
	p, ok := r.bySlug[slug]
	if !ok {
		return domain.Post{}, domain.ErrNotFound
	}
	return p, nil
}

func parse(md goldmark.Markdown, src []byte) (domain.Post, error) {
	if err := rejectDuplicateKeys(src); err != nil {
		return domain.Post{}, err
	}
	ctx := parser.NewContext()
	doc := md.Parser().Parse(text.NewReader(src), parser.WithContext(ctx))
	fm := meta.Get(ctx)

	title, err := stringField(fm, "title")
	if err != nil {
		return domain.Post{}, err
	}
	slug, err := stringField(fm, "slug")
	if err != nil {
		return domain.Post{}, err
	}
	if !slugPattern.MatchString(slug) {
		return domain.Post{}, fmt.Errorf("invalid slug %q (use lowercase letters, digits and dashes)", slug)
	}
	date, err := dateField(fm, "date")
	if err != nil {
		return domain.Post{}, err
	}
	accessText, err := stringField(fm, "access")
	if err != nil {
		return domain.Post{}, err
	}
	access, err := domain.ParseAccess(accessText)
	if err != nil {
		return domain.Post{}, err
	}

	excerpt := ""
	if v, ok := fm["excerpt"]; ok {
		excerpt, _ = v.(string)
	}
	if strings.TrimSpace(excerpt) == "" {
		if access != domain.AccessPublic {
			// Gated viewers see only the excerpt, so it must be the post's
			// opening paragraph, never text taken from further down.
			opening, ok := openingParagraph(doc, src)
			if !ok {
				return domain.Post{}, errors.New("a members/paid post must start with a paragraph or set `excerpt` in its front matter")
			}
			excerpt = opening
		} else {
			excerpt = firstParagraph(doc, src)
		}
	}

	var body bytes.Buffer
	if err := md.Renderer().Render(&body, src, doc); err != nil {
		return domain.Post{}, fmt.Errorf("render markdown: %w", err)
	}
	return domain.Post{
		Slug: slug, Title: title, Excerpt: strings.TrimSpace(excerpt),
		HTML: body.String(), Date: date, Access: access,
	}, nil
}

func stringField(fm map[string]any, key string) (string, error) {
	v, ok := fm[key]
	if !ok {
		return "", fmt.Errorf("missing front matter field %q", key)
	}
	s, ok := v.(string)
	if !ok || strings.TrimSpace(s) == "" {
		return "", fmt.Errorf("front matter field %q must be a non-empty string", key)
	}
	return strings.TrimSpace(s), nil
}

func dateField(fm map[string]any, key string) (time.Time, error) {
	v, ok := fm[key]
	if !ok {
		return time.Time{}, fmt.Errorf("missing front matter field %q", key)
	}
	switch d := v.(type) {
	case time.Time: // YAML may decode an unquoted date itself
		return d.UTC(), nil
	case string:
		t, err := time.Parse("2006-01-02", strings.TrimSpace(d))
		if err != nil {
			return time.Time{}, fmt.Errorf("front matter field %q must be YYYY-MM-DD: %w", key, err)
		}
		return t, nil
	default:
		return time.Time{}, fmt.Errorf("front matter field %q must be YYYY-MM-DD", key)
	}
}

// firstParagraph returns the plain text of the document's first paragraph,
// wherever it appears.
func firstParagraph(doc ast.Node, src []byte) string {
	for n := doc.FirstChild(); n != nil; n = n.NextSibling() {
		if n.Kind() == ast.KindParagraph {
			return paragraphText(n, src)
		}
	}
	return ""
}

func paragraphText(n ast.Node, src []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		if t, ok := c.(*ast.Text); ok {
			b.Write(t.Segment.Value(src))
			if t.SoftLineBreak() || t.HardLineBreak() {
				b.WriteByte(' ')
			}
		}
		return ast.WalkContinue, nil
	})
	return strings.TrimSpace(b.String())
}

// openingParagraph returns the text of the document's first block if it is a
// non-empty paragraph.
func openingParagraph(doc ast.Node, src []byte) (string, bool) {
	first := doc.FirstChild()
	if first == nil || first.Kind() != ast.KindParagraph {
		return "", false
	}
	text := paragraphText(first, src)
	return text, text != ""
}

// rejectDuplicateKeys fails when the front matter repeats a key. The Markdown
// parser keeps the last value, so a stray second `access:` line could turn a
// paid post public without any error.
func rejectDuplicateKeys(src []byte) error {
	rest, ok := bytes.CutPrefix(src, []byte("---\n"))
	if !ok {
		return nil // missing front matter is reported by the field checks
	}
	block, _, found := bytes.Cut(rest, []byte("\n---"))
	if !found {
		return nil
	}
	var fm map[string]any
	if err := yaml.Unmarshal(block, &fm); err != nil {
		return fmt.Errorf("invalid front matter: %w", err) // yaml.v3 rejects repeated keys
	}
	return nil
}
