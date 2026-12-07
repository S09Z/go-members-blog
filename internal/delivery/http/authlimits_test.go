package delivery

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func form(email string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/signin", strings.NewReader(url.Values{"email": {email}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.RemoteAddr = "9.9.9.9:1234"
	return r
}

func TestRules_Values(t *testing.T) {
	tests := []struct {
		rule  func(bool) (string, int, time.Duration)
		name  string
		limit int
		win   time.Duration
	}{
		{func(b bool) (string, int, time.Duration) { r := SignInIPRule(b); return r.Name, r.Limit, r.Window }, "signin-ip", 10, 15 * time.Minute},
		{func(b bool) (string, int, time.Duration) { r := SignInEmailRule(b); return r.Name, r.Limit, r.Window }, "signin-email", 100, time.Hour},
		{func(b bool) (string, int, time.Duration) { r := SignUpRule(b); return r.Name, r.Limit, r.Window }, "signup-ip", 5, time.Hour},
		{func(b bool) (string, int, time.Duration) { r := ResetRequestRule(b); return r.Name, r.Limit, r.Window }, "reset-ip", 5, time.Hour},
		{func(b bool) (string, int, time.Duration) { r := ResetEmailRule(b); return r.Name, r.Limit, r.Window }, "reset-email", 3, time.Hour},
		{func(b bool) (string, int, time.Duration) { r := ResetConfirmRule(b); return r.Name, r.Limit, r.Window }, "reset-confirm-ip", 10, time.Hour},
		{func(b bool) (string, int, time.Duration) { r := VerifyConfirmRule(b); return r.Name, r.Limit, r.Window }, "verify-confirm-ip", 10, time.Hour},
		{func(b bool) (string, int, time.Duration) { r := VerifyResendRule(b); return r.Name, r.Limit, r.Window }, "resend-ip", 3, time.Hour},
		{func(b bool) (string, int, time.Duration) {
			r := GitHubCallbackRule(b)
			return r.Name, r.Limit, r.Window
		}, "oauth-callback-ip", 10, 15 * time.Minute},
	}
	for _, tt := range tests {
		n, l, w := tt.rule(false)
		if n != tt.name || l != tt.limit || w != tt.win {
			t.Errorf("%s: got %s %d %v", tt.name, n, l, w)
		}
	}
}

func TestSignInEmailRule_KeyIsNormalized(t *testing.T) {
	k := SignInEmailRule(false).KeyFunc
	if a, b := k(form("A@Example.com")), k(form("  a@example.com ")); a != b {
		t.Fatalf("keys differ: %q vs %q", a, b)
	}
	if strings.Contains(k(form("a@example.com")), "example") {
		t.Fatal("key contains the raw email")
	}
}

func TestResetEmailRule_KeyedLikeSignInEmail(t *testing.T) {
	reset, signIn := ResetEmailRule(false).KeyFunc, SignInEmailRule(false).KeyFunc
	for _, email := range []string{"A@Example.com", "  a@example.com ", "not-an-email"} {
		if a, b := reset(form(email)), signIn(form(email)); a != b {
			t.Errorf("%q: keys differ: %q vs %q", email, a, b)
		}
	}
}

func TestSignInEmailRule_InvalidEmailKeyedOnHash(t *testing.T) {
	k := SignInEmailRule(false).KeyFunc
	a, b := k(form("not-an-email")), k(form("other"))
	if a == b || strings.Contains(a, "not-an-email") {
		t.Fatalf("bad key %q / %q", a, b)
	}
}

func TestSignInEmailRule_BodyStillReadableDownstream(t *testing.T) {
	r := form("a@example.com")
	SignInEmailRule(false).KeyFunc(r)
	if r.PostFormValue("email") != "a@example.com" {
		t.Fatal("form not available after keying")
	}
}

func TestIPRules_UseClientIP(t *testing.T) {
	r := form("x")
	r.Header.Set("X-Forwarded-For", "1.1.1.1")
	if got := SignUpRule(true).KeyFunc(r); got != "1.1.1.1" {
		t.Fatalf("trusted: %q", got)
	}
	if got := SignUpRule(false).KeyFunc(r); got != "9.9.9.9" {
		t.Fatalf("untrusted: %q", got)
	}
}

func TestLimitFormBody_CapsBody(t *testing.T) {
	var readErr error
	h := LimitFormBody(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, readErr = io.Copy(io.Discard, r.Body)
	}))
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(strings.Repeat("a", maxFormBytes+1)))
	r.ContentLength = -1 // chunked: the declared length cannot catch it
	h.ServeHTTP(httptest.NewRecorder(), r)
	if readErr == nil {
		t.Fatal("oversize body was read without error")
	}
}

func TestLimitFormBody_RejectsDeclaredOversize(t *testing.T) {
	h := LimitFormBody(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("handler ran") }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(strings.Repeat("a", maxFormBytes+1))))
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d", rec.Code)
	}
}
