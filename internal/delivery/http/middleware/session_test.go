package middleware_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	"github.com/s09z/go-members-blog/internal/auth/usecase"
	"github.com/s09z/go-members-blog/internal/delivery/http/middleware"
	member "github.com/s09z/go-members-blog/internal/member/domain"
)

type fakeAuth struct {
	m   member.Member
	err error
	got string

	renewal    usecase.Renewal
	refreshErr error
	refreshed  []string
}

func (f *fakeAuth) Authenticate(_ context.Context, tok string) (member.Member, error) {
	f.got = tok
	return f.m, f.err
}

func (f *fakeAuth) Refresh(_ context.Context, tok string) (usecase.Renewal, error) {
	f.refreshed = append(f.refreshed, tok)
	return f.renewal, f.refreshErr
}

// expired is a fakeAuth whose sessions are all dead and whose renewals give a
// full new pair.
func expired() *fakeAuth {
	return &fakeAuth{
		err: authdomain.ErrSessionNotFound,
		renewal: usecase.Renewal{
			Member: member.Member{ID: "m1"},
			Tokens: usecase.Tokens{Session: "new-session", Refresh: "new-refresh"},
		},
	}
}

func serve(t *testing.T, a *fakeAuth, cookies ...*http.Cookie) (*httptest.ResponseRecorder, *member.Member) {
	t.Helper()
	var seen *member.Member
	h := middleware.Session(a)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = middleware.MemberFrom(r.Context())
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec, seen
}

func sessionCookie(v string) *http.Cookie {
	return &http.Cookie{Name: middleware.SessionCookie, Value: v}
}
func refreshCookie(v string) *http.Cookie {
	return &http.Cookie{Name: middleware.RefreshCookie, Value: v}
}

const (
	sessionMaxAge = 15 * 60
	refreshMaxAge = 30 * 24 * 60 * 60
)

// wantCookies checks that the response sets exactly the named cookies, each
// with the shared attributes. A negative maxAge means cleared.
func wantCookies(t *testing.T, rec *httptest.ResponseRecorder, want map[string]struct {
	value  string
	maxAge int
},
) {
	t.Helper()
	got := rec.Result().Cookies()
	if len(got) != len(want) {
		t.Fatalf("got %d cookies, want %d: %v", len(got), len(want), got)
	}
	for _, c := range got {
		w, ok := want[c.Name]
		if !ok || c.Value != w.value || c.MaxAge != w.maxAge || c.Path != "/" || c.Domain != "" ||
			!c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode {
			t.Errorf("cookie = %+v, want value %q MaxAge %d HttpOnly Secure Lax Path=/", c, w.value, w.maxAge)
		}
	}
}

type cookies = map[string]struct {
	value  string
	maxAge int
}

func TestSession_NoCookieIsAnonymous(t *testing.T) {
	a := &fakeAuth{}
	rec, seen := serve(t, a)
	if seen != nil || rec.Code != http.StatusOK || a.got != "" || len(a.refreshed) != 0 {
		t.Fatalf("seen=%v code=%d got=%q refreshed=%d", seen, rec.Code, a.got, len(a.refreshed))
	}
	wantCookies(t, rec, cookies{})
}

func TestSession_ValidCookieLoadsMember(t *testing.T) {
	a := &fakeAuth{m: member.Member{ID: "m1"}}
	rec, seen := serve(t, a, sessionCookie("tok"), refreshCookie("r"))
	if seen == nil || seen.ID != "m1" || a.got != "tok" {
		t.Fatalf("seen=%v got=%q", seen, a.got)
	}
	// A live session is never renewed.
	if len(a.refreshed) != 0 {
		t.Fatal("refresh called for a live session")
	}
	wantCookies(t, rec, cookies{})
}

func TestSession_InvalidCookieIsCleared(t *testing.T) {
	a := &fakeAuth{err: authdomain.ErrSessionNotFound}
	rec, seen := serve(t, a, sessionCookie("stale"))
	if seen != nil || rec.Code != http.StatusOK || len(a.refreshed) != 0 {
		t.Fatalf("want anonymous 200, got seen=%v code=%d", seen, rec.Code)
	}
	wantCookies(t, rec, cookies{middleware.SessionCookie: {"", -1}})
}

func TestSessionMiddleware_RenewsExpiredSession(t *testing.T) {
	tests := []struct {
		name    string
		cookies []*http.Cookie
		wantGot string // the session value looked up
	}{
		{"no session cookie", []*http.Cookie{refreshCookie("r1")}, ""},
		{"empty session cookie", []*http.Cookie{sessionCookie(""), refreshCookie("r1")}, ""},
		{"unknown session", []*http.Cookie{sessionCookie("stale"), refreshCookie("r1")}, "stale"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := expired()
			rec, seen := serve(t, a, tt.cookies...)
			if rec.Code != http.StatusOK || seen == nil || seen.ID != "m1" {
				t.Fatalf("code=%d seen=%v, want the renewed member", rec.Code, seen)
			}
			if a.got != tt.wantGot || len(a.refreshed) != 1 || a.refreshed[0] != "r1" {
				t.Fatalf("authenticated %q, refreshed %d times", a.got, len(a.refreshed))
			}
			wantCookies(t, rec, cookies{
				middleware.SessionCookie: {"new-session", sessionMaxAge},
				middleware.RefreshCookie: {"new-refresh", refreshMaxAge},
			})
		})
	}
}

func TestSessionMiddleware_GraceRenewalKeepsRefreshCookie(t *testing.T) {
	a := expired()
	a.renewal.Tokens.Refresh = ""
	rec, seen := serve(t, a, refreshCookie("r1"))
	if seen == nil || seen.ID != "m1" {
		t.Fatalf("seen=%v, want the renewed member", seen)
	}
	wantCookies(t, rec, cookies{middleware.SessionCookie: {"new-session", sessionMaxAge}})
}

func TestSessionMiddleware_FailedRenewalClearsBothCookies(t *testing.T) {
	for name, sent := range map[string][]*http.Cookie{
		"refresh only":        {refreshCookie("dead")},
		"session and refresh": {sessionCookie("stale"), refreshCookie("dead")},
	} {
		t.Run(name, func(t *testing.T) {
			a := &fakeAuth{err: authdomain.ErrSessionNotFound, refreshErr: authdomain.ErrSessionNotFound}
			rec, seen := serve(t, a, sent...)
			if rec.Code != http.StatusOK || seen != nil {
				t.Fatalf("code=%d seen=%v, want anonymous 200", rec.Code, seen)
			}
			wantCookies(t, rec, cookies{middleware.SessionCookie: {"", -1}, middleware.RefreshCookie: {"", -1}})
		})
	}
}

func TestSession_InfrastructureErrorIs500(t *testing.T) {
	down := errors.New("db down")
	tests := []struct {
		name        string
		auth        *fakeAuth
		wantRefresh int
	}{
		{"looking up the session", &fakeAuth{err: down}, 0},
		{"renewing", &fakeAuth{err: authdomain.ErrSessionNotFound, refreshErr: down}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var log bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })

			rec, _ := serve(t, tt.auth, sessionCookie("secret-session"), refreshCookie("secret-refresh"))
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("code = %d, want 500", rec.Code)
			}
			if rec.Header().Get("Set-Cookie") != "" {
				t.Errorf("cookies must not change on infrastructure errors")
			}
			if len(tt.auth.refreshed) != tt.wantRefresh {
				t.Errorf("refresh calls = %d, want %d", len(tt.auth.refreshed), tt.wantRefresh)
			}
			if !strings.Contains(log.String(), "db down") || strings.Contains(log.String(), "secret-") {
				t.Errorf("log must name the error and no token: %s", log.String())
			}
		})
	}
}
