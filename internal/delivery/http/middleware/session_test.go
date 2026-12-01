package middleware_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	"github.com/s09z/go-members-blog/internal/delivery/http/middleware"
	member "github.com/s09z/go-members-blog/internal/member/domain"
)

type fakeAuth struct {
	m   member.Member
	err error
	got string
}

func (f *fakeAuth) Authenticate(_ context.Context, tok string) (member.Member, error) {
	f.got = tok
	return f.m, f.err
}

func serve(t *testing.T, a *fakeAuth, cookie *http.Cookie) (*httptest.ResponseRecorder, *member.Member) {
	t.Helper()
	var seen *member.Member
	h := middleware.Session(a, "session")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = middleware.MemberFrom(r.Context())
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec, seen
}

func TestSession_NoCookieIsAnonymous(t *testing.T) {
	a := &fakeAuth{}
	rec, seen := serve(t, a, nil)
	if seen != nil || rec.Code != http.StatusOK || a.got != "" {
		t.Fatalf("seen=%v code=%d got=%q", seen, rec.Code, a.got)
	}
}

func TestSession_ValidCookieLoadsMember(t *testing.T) {
	a := &fakeAuth{m: member.Member{ID: "m1"}}
	_, seen := serve(t, a, &http.Cookie{Name: "session", Value: "tok"})
	if seen == nil || seen.ID != "m1" || a.got != "tok" {
		t.Fatalf("seen=%v got=%q", seen, a.got)
	}
}

func TestSession_InvalidCookieIsCleared(t *testing.T) {
	a := &fakeAuth{err: authdomain.ErrSessionNotFound}
	rec, seen := serve(t, a, &http.Cookie{Name: "session", Value: "stale"})
	if seen != nil || rec.Code != http.StatusOK {
		t.Fatalf("want anonymous 200, got seen=%v code=%d", seen, rec.Code)
	}
	sc := rec.Header().Get("Set-Cookie")
	for _, want := range []string{"session=", "Max-Age=0", "HttpOnly", "Secure", "SameSite=Lax", "Path=/"} {
		if !strings.Contains(sc, want) {
			t.Errorf("Set-Cookie %q missing %q", sc, want)
		}
	}
	if strings.Contains(sc, "stale") {
		t.Errorf("Set-Cookie echoes the old value: %q", sc)
	}
}

func TestSession_InfrastructureErrorIs500(t *testing.T) {
	a := &fakeAuth{err: errors.New("db down")}
	rec, _ := serve(t, a, &http.Cookie{Name: "session", Value: "tok"})
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("code = %d, want 500", rec.Code)
	}
	if rec.Header().Get("Set-Cookie") != "" {
		t.Errorf("cookie must not be cleared on infrastructure errors")
	}
}
