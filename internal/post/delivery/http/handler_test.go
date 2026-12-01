package posthttp_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/s09z/go-members-blog/content"
	delivery "github.com/s09z/go-members-blog/internal/delivery/http"
	"github.com/s09z/go-members-blog/internal/delivery/http/httperr"
	memberdomain "github.com/s09z/go-members-blog/internal/member/domain"
	posthttp "github.com/s09z/go-members-blog/internal/post/delivery/http"
	postdomain "github.com/s09z/go-members-blog/internal/post/domain"
	"github.com/s09z/go-members-blog/internal/post/repository/embedfs"
	"github.com/s09z/go-members-blog/internal/post/usecase"
)

// router builds the real router with the shipped posts. When viewer is not
// nil, every request is served as that member (stand-in for Plan 2's session
// middleware).
func router(t *testing.T, viewer *memberdomain.Member) http.Handler {
	t.Helper()
	repo, err := embedfs.New(content.Posts)
	if err != nil {
		t.Fatalf("load posts: %v", err)
	}
	l := slog.New(slog.NewTextHandler(io.Discard, nil))
	errs := httperr.New(l, httperr.Mapping{Err: postdomain.ErrNotFound, Status: http.StatusNotFound})
	h := delivery.NewRouter(delivery.RouterDeps{
		Logger: l, Errors: errs,
		Modules: []delivery.Module{posthttp.New(usecase.NewService(repo), errs)},
		Health:  func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") },
	})
	if viewer == nil {
		return h
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r.WithContext(delivery.WithViewer(r.Context(), viewer)))
	})
}

func get(t *testing.T, h http.Handler, path string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec.Code, rec.Body.String()
}

func TestIndex_ListsAllTitlesNewestFirst(t *testing.T) {
	code, body := get(t, router(t, nil), "/")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	titles := []string{"Why I cancelled every subscription", "Rebuilding my budget app in a weekend", "Welcome to the blog"} // 12-01, 11-30, 11-28
	last := -1
	for _, title := range titles {
		i := strings.Index(body, title)
		if i < 0 {
			t.Fatalf("index missing %q", title)
		}
		if i < last {
			t.Fatalf("%q is out of order (newest first expected)", title)
		}
		last = i
	}
}

func TestPostPage_PublicShowsBody(t *testing.T) {
	code, body := get(t, router(t, nil), "/posts/welcome")
	if code != http.StatusOK || !strings.Contains(body, "BODY-MARKER-PUBLIC") {
		t.Fatalf("status %d, body has marker: %v", code, strings.Contains(body, "BODY-MARKER-PUBLIC"))
	}
}

func TestPostPage_PaidHidesBody(t *testing.T) {
	code, body := get(t, router(t, nil), "/posts/why-i-cancelled-everything")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if strings.Contains(body, "BODY-MARKER-PAID") {
		t.Fatal("anonymous viewer must not receive the paid body")
	}
	for _, want := range []string{"Twelve small subscriptions", "Become a paid member to read the rest."} {
		if !strings.Contains(body, want) {
			t.Errorf("page missing %q", want)
		}
	}
}

func TestPostPage_MembersHidesBody(t *testing.T) {
	code, body := get(t, router(t, nil), "/posts/rebuilding-my-budget-app")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if strings.Contains(body, "BODY-MARKER-MEMBERS") {
		t.Fatal("anonymous viewer must not receive the members-only body")
	}
	if !strings.Contains(body, "Sign in to read the rest.") {
		t.Error("page should invite the visitor to sign in")
	}
}

func TestPostPage_MemberSeesMembersBodyButNotPaid(t *testing.T) {
	free := &memberdomain.Member{ID: "1", Name: "Free", Tier: memberdomain.TierFree}
	h := router(t, free)
	_, members := get(t, h, "/posts/rebuilding-my-budget-app")
	if !strings.Contains(members, "BODY-MARKER-MEMBERS") {
		t.Error("a signed-in member should read members-only posts")
	}
	_, paid := get(t, h, "/posts/why-i-cancelled-everything")
	if strings.Contains(paid, "BODY-MARKER-PAID") {
		t.Error("a free member must not read paid posts")
	}
}

func TestPostPage_PaidMemberSeesPaidBody(t *testing.T) {
	m := &memberdomain.Member{ID: "2", Name: "Pat", Tier: memberdomain.TierPaid}
	_, body := get(t, router(t, m), "/posts/why-i-cancelled-everything")
	if !strings.Contains(body, "BODY-MARKER-PAID") {
		t.Error("a paid member should read paid posts")
	}
}

func TestPostPage_OddSlugs404(t *testing.T) {
	h := router(t, nil)
	for _, slug := range []string{"..%2f..%2fetc", strings.Repeat("a", 5000), url.PathEscape("ไทย"), "%00", "a%20b"} {
		code, body := get(t, h, "/posts/"+slug)
		if code != http.StatusNotFound {
			t.Errorf("slug %.20q: status = %d, want 404", slug, code)
		}
		if !strings.Contains(body, "<html") {
			t.Errorf("slug %.20q: expected the HTML 404 page", slug)
		}
	}
}
