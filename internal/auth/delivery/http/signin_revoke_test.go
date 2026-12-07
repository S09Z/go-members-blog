package authhttp

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"testing"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	"github.com/s09z/go-members-blog/internal/auth/usecase"
	"github.com/s09z/go-members-blog/internal/delivery/http/middleware"
)

// previousSignIn is the pair of cookies of a browser that is already signed in.
func previousSignIn() []*http.Cookie {
	return []*http.Cookie{
		{Name: middleware.SessionCookie, Value: "old-session"},
		{Name: middleware.RefreshCookie, Value: "old-refresh"},
	}
}

func TestSignIn_RevokesThePreviousSignIn(t *testing.T) {
	both := previousSignIn()
	tests := []struct {
		name    string
		cookies []*http.Cookie
		want    usecase.Tokens
		calls   []string
	}{
		{"both cookies", both, usecase.Tokens{Session: "old-session", Refresh: "old-refresh"},
			[]string{"signin:a@example.com", "signout"}},
		{"session only", both[:1], usecase.Tokens{Session: "old-session"},
			[]string{"signin:a@example.com", "signout"}},
		{"refresh only", both[1:], usecase.Tokens{Refresh: "old-refresh"},
			[]string{"signin:a@example.com", "signout"}},
		{"no cookies", nil, usecase.Tokens{}, []string{"signin:a@example.com"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t, true)
			rec := e.post("/signin", url.Values{"email": {"a@example.com"}, "password": {"x"}}, tt.cookies...)
			if rec.Code != http.StatusSeeOther {
				t.Fatalf("status = %d, want 303", rec.Code)
			}
			if e.svc.signedOut != tt.want || !slices.Equal(e.svc.calls, tt.calls) {
				t.Fatalf("signed out %+v, calls %v; want %+v, %v", e.svc.signedOut, e.svc.calls, tt.want, tt.calls)
			}
			// The new cookies are the only ones set.
			if got := cookieNamed(t, rec, middleware.SessionCookie).Value; got != "raw-session-token" {
				t.Fatalf("session cookie = %q, want the new token", got)
			}
			if n := len(rec.Result().Cookies()); n != 2 {
				t.Fatalf("got %d cookies, want 2", n)
			}
		})
	}
}

func TestSignIn_FailureRevokesNothing(t *testing.T) {
	tests := []struct {
		name     string
		password string
		err      error
		want     int
	}{
		{"missing password", "", nil, http.StatusUnprocessableEntity},
		{"bad credentials", "x", authdomain.ErrInvalidCredentials, http.StatusUnauthorized},
		{"service error", "x", errBoom, http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t, true)
			e.svc.signInErr = tt.err
			rec := e.post("/signin", url.Values{"email": {"a@example.com"}, "password": {tt.password}},
				previousSignIn()...)
			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d", rec.Code, tt.want)
			}
			if slices.Contains(e.svc.calls, "signout") || len(rec.Result().Cookies()) != 0 {
				t.Fatalf("calls %v, cookies %v; want no revocation and no cookies", e.svc.calls, rec.Result().Cookies())
			}
		})
	}
}

func TestSignIn_RevocationFailureSetsNoCookies(t *testing.T) {
	e := newEnv(t, true)
	e.svc.signOutErr = fmt.Errorf("sign out: %w", errBoom)
	rec := e.post("/signin", url.Values{"email": {"a@example.com"}, "password": {"x"}}, previousSignIn()...)
	if rec.Code != http.StatusInternalServerError || rec.Header().Get("Location") != "" {
		t.Fatalf("got %d -> %q, want the 500 page", rec.Code, rec.Header().Get("Location"))
	}
	if cookies := rec.Result().Cookies(); len(cookies) != 0 {
		t.Fatalf("got cookies %v, want none", cookies)
	}
}

func TestCallback_RevokesThePreviousSignIn(t *testing.T) {
	both := previousSignIn()
	tests := []struct {
		name    string
		cookies []*http.Cookie
		want    []usecase.Tokens
	}{
		{"both cookies", both, []usecase.Tokens{{Session: "old-session", Refresh: "old-refresh"}}},
		{"session only", both[:1], []usecase.Tokens{{Session: "old-session"}}},
		{"refresh only", both[1:], []usecase.Tokens{{Refresh: "old-refresh"}}},
		{"no cookies", nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newGitHubEnv(t)
			cookies := append([]*http.Cookie{stateCookie(testState + "." + testVerifier)}, tt.cookies...)
			rec := e.callback(url.Values{"state": {testState}, "code": {testCode}}, cookies...)
			if rec.Code != http.StatusSeeOther {
				t.Fatalf("status = %d, want 303", rec.Code)
			}
			if !slices.Equal(e.previous.signedOut, tt.want) {
				t.Fatalf("signed out %+v, want %+v", e.previous.signedOut, tt.want)
			}
			if got := cookieNamed(t, rec, middleware.SessionCookie).Value; got != "session-token-1" {
				t.Fatalf("session cookie = %q, want the new token", got)
			}
		})
	}
}

func TestCallback_FailureRevokesNothing(t *testing.T) {
	tests := []struct {
		name  string
		state string
		setup func(githubEnv)
	}{
		{"rejected state", "other-state", func(githubEnv) {}},
		{"session fails", testState, func(e githubEnv) { e.sessions.err = errBoom }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newGitHubEnv(t)
			tt.setup(e)
			cookies := append([]*http.Cookie{stateCookie(tt.state + "." + testVerifier)}, previousSignIn()...)
			rec := e.callback(url.Values{"state": {testState}, "code": {testCode}}, cookies...)
			if rec.Code == http.StatusSeeOther {
				t.Fatalf("status = %d, want a failure", rec.Code)
			}
			if len(e.previous.signedOut) != 0 {
				t.Fatalf("signed out %+v, want nothing", e.previous.signedOut)
			}
			assertCleared(t, rec)
		})
	}
}

func TestCallback_RevocationFailureSetsNoSignInCookies(t *testing.T) {
	e := newGitHubEnv(t)
	e.previous.err = errBoom
	cookies := append([]*http.Cookie{stateCookie(testState + "." + testVerifier)}, previousSignIn()...)
	rec := e.callback(url.Values{"state": {testState}, "code": {testCode}}, cookies...)
	if rec.Code != http.StatusInternalServerError || rec.Header().Get("Location") != "" {
		t.Fatalf("got %d -> %q, want the 500 page", rec.Code, rec.Header().Get("Location"))
	}
	assertCleared(t, rec) // only the state cookie
}
