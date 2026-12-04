package authhttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func newResetLimitEnv(t *testing.T) (env, *countingLimiter) {
	t.Helper()
	l := &countingLimiter{calls: map[string]int{}}
	return newEnvWith(t, true, func(d *Deps) { d.Limiter = l }), l
}

func (e env) resetFrom(remoteAddr, email string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/reset", strings.NewReader(url.Values{"email": {email}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.RemoteAddr = remoteAddr
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, r)
	return rec
}

// ip gives each request its own client address, so the IP rule never applies.
func ip(n int) string { return "10.0.0." + strconv.Itoa(n) + ":1" }

func TestResetRequest_PerEmailLimit(t *testing.T) {
	tests := []struct {
		name   string
		emails []string // requests before the one under test, each from its own IP
		last   string
		sent   bool // the last request reaches the service
	}{
		{"third request is sent", []string{"v@example.com", "v@example.com"}, "v@example.com", true},
		{"fourth request is not", []string{"v@example.com", "v@example.com", "v@example.com"}, "v@example.com", false},
		{"case and space variants share the bucket",
			[]string{"V@Example.com", "  v@example.com ", "v@EXAMPLE.COM"}, "v@example.com", false},
		{"another email is unaffected",
			[]string{"v@example.com", "v@example.com", "v@example.com"}, "other@example.com", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, _ := newResetLimitEnv(t)
			var normal *httptest.ResponseRecorder
			for i, email := range tt.emails {
				normal = e.resetFrom(ip(i), email)
			}
			before := len(e.svc.calls)

			rec := e.resetFrom(ip(len(tt.emails)), tt.last)

			if sent := len(e.svc.calls) > before; sent != tt.sent {
				t.Fatalf("reached the service = %t, want %t (calls %v)", sent, tt.sent, e.svc.calls)
			}
			if rec.Code != http.StatusOK || rec.Code != normal.Code || rec.Body.String() != normal.Body.String() {
				t.Fatalf("response differs from a normal one: %d vs %d", rec.Code, normal.Code)
			}
			if got, want := rec.Header(), normal.Header(); len(got) != len(want) ||
				!slices.Equal(got.Values("Content-Type"), want.Values("Content-Type")) || got.Get("Retry-After") != "" {
				t.Fatalf("headers differ: %v vs %v", got, want)
			}
		})
	}
}

// A request over the account's limit takes at least as long as any other.
func TestResetRequest_OverEmailLimitStillPadded(t *testing.T) {
	l := &countingLimiter{calls: map[string]int{}}
	svc := &fakeService{}
	h := New(Deps{Service: svc, Limiter: l, Clock: &fixedClock{t: time.Unix(0, 0)}})
	h.floor = 60 * time.Millisecond
	mux := http.NewServeMux()
	h.Register(mux)
	e := env{svc: svc, mux: mux}
	for i := range 3 {
		e.resetFrom(ip(i), "v@example.com")
	}

	began := time.Now()
	e.resetFrom(ip(3), "v@example.com")

	if d := time.Since(began); d < 55*time.Millisecond {
		t.Fatalf("answered after %v", d)
	}
	if len(svc.calls) != 3 {
		t.Fatalf("calls = %v, want 3", svc.calls)
	}
}

func TestResetRequest_IPRejectedRequestsDoNotCountAgainstAccount(t *testing.T) {
	e, l := newResetLimitEnv(t)
	var last *httptest.ResponseRecorder
	for range 20 {
		last = e.resetFrom("9.9.9.9:1", "victim@example.com")
	}
	if last.Code != http.StatusTooManyRequests {
		t.Fatalf("flooding client: status %d, want 429", last.Code)
	}
	if ipN, account := l.bucket(t, "reset-ip"), l.bucket(t, "reset-email"); ipN != 20 || account != 5 {
		t.Fatalf("ip bucket %d, account bucket %d; want 20 and 5", ipN, account)
	}
}

func TestResetRequest_EmptyEmailDoesNotCount(t *testing.T) {
	e, l := newResetLimitEnv(t)
	if rec := e.resetFrom("9.9.9.9:1", "  "); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d", rec.Code)
	}
	for key := range l.calls {
		if strings.HasPrefix(key, "reset-email:") {
			t.Fatalf("empty email was counted: %v", l.calls)
		}
	}
}

// ruleErrLimiter fails for one rule and allows every other.
type ruleErrLimiter struct{ rule string }

func (l ruleErrLimiter) Allow(_ context.Context, key string, _ int, _ time.Duration) (bool, error) {
	if strings.HasPrefix(key, l.rule+":") {
		return false, errors.New("database down")
	}
	return true, nil
}

func TestResetRequest_EmailLimiterErrorFailsClosed(t *testing.T) {
	e := newEnvWith(t, true, func(d *Deps) { d.Limiter = ruleErrLimiter{rule: "reset-email"} })

	rec := e.resetFrom("9.9.9.9:1", "v@example.com")

	if rec.Code != http.StatusInternalServerError || len(e.svc.calls) != 0 {
		t.Fatalf("status %d calls %v, want 500 and no service call", rec.Code, e.svc.calls)
	}
}
