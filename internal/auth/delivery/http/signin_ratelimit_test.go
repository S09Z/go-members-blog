package authhttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// countingLimiter counts every call per bucket and allows up to the limit, as
// one window of the Postgres limiter does.
type countingLimiter struct{ calls map[string]int }

func (l *countingLimiter) Allow(_ context.Context, key string, limit int, _ time.Duration) (bool, error) {
	l.calls[key]++
	return l.calls[key] <= limit, nil
}

// bucket returns the calls counted under the one rule of that name.
func (l *countingLimiter) bucket(t *testing.T, rule string) int {
	t.Helper()
	var counts []int
	for key, n := range l.calls {
		if strings.HasPrefix(key, rule+":") {
			counts = append(counts, n)
		}
	}
	if len(counts) != 1 {
		t.Fatalf("got %d %s buckets, want 1", len(counts), rule)
	}
	return counts[0]
}

func newSignInLimitEnv(t *testing.T) (env, *countingLimiter) {
	t.Helper()
	l := &countingLimiter{calls: map[string]int{}}
	return newEnvWith(t, true, func(d *Deps) { d.Limiter = l }), l
}

func (e env) signInFrom(remoteAddr string) *httptest.ResponseRecorder {
	v := url.Values{"email": {"victim@example.com"}, "password": {"correct horse battery"}}
	r := httptest.NewRequest(http.MethodPost, "/signin", strings.NewReader(v.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.RemoteAddr = remoteAddr
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, r)
	return rec
}

func TestSignIn_IPRejectedAttemptsDoNotCountAgainstAccount(t *testing.T) {
	e, l := newSignInLimitEnv(t)
	for range 150 {
		e.signInFrom("9.9.9.9:1")
	}
	if ip, account := l.bucket(t, "signin-ip"), l.bucket(t, "signin-email"); ip != 150 || account != 10 {
		t.Fatalf("ip bucket %d, account bucket %d; want 150 and 10", ip, account)
	}
}

func TestSignIn_OneLimitedClientDoesNotLockTheAccount(t *testing.T) {
	e, _ := newSignInLimitEnv(t)
	var last *httptest.ResponseRecorder
	for range 150 {
		last = e.signInFrom("9.9.9.9:1")
	}
	if last.Code != http.StatusTooManyRequests {
		t.Fatalf("flooding client: status %d, want 429", last.Code)
	}
	if rec := e.signInFrom("8.8.8.8:1"); rec.Code != http.StatusSeeOther {
		t.Fatalf("same account from another IP: status %d, want 303", rec.Code)
	}
}
