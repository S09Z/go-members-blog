package authhttp

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/s09z/go-members-blog/internal/auth/usecase"
	"github.com/s09z/go-members-blog/internal/delivery/http/httperr"
)

type countingFinisher struct{ calls int }

func (f *countingFinisher) FinishSignIn(context.Context, string, string, string, string) (usecase.Tokens, error) {
	f.calls++
	return usecase.Tokens{Session: "session-token"}, nil
}

type fixedStarter struct{}

func (fixedStarter) Begin() (string, string, string, error) {
	return "https://provider.example/authorize", testState, testVerifier, nil
}

type recordingLimiter struct {
	allow bool
	err   error
	keys  []string
}

func (l *recordingLimiter) Allow(_ context.Context, key string, _ int, _ time.Duration) (bool, error) {
	l.keys = append(l.keys, key)
	return l.allow, l.err
}

// providerMux mounts both providers on one limiter and one use case.
func providerMux(d ProviderDeps) *http.ServeMux {
	d.Provider = fixedStarter{}
	d.Errors = httperr.New(slog.New(slog.NewTextHandler(io.Discard, nil)))
	mux := http.NewServeMux()
	NewProviderHandler(usecase.ProviderGitHub, d).Register(mux)
	NewProviderHandler(usecase.ProviderGoogle, d).Register(mux)
	return mux
}

func TestCallback_RateLimit(t *testing.T) {
	tests := []struct {
		name       string
		limiter    recordingLimiter
		status     int
		retryAfter string
		calls      int
	}{
		{"allowed", recordingLimiter{allow: true}, http.StatusSeeOther, "", 1},
		{"limited", recordingLimiter{}, http.StatusTooManyRequests, "900", 0},
		{"limiter fails", recordingLimiter{err: errBoom}, http.StatusInternalServerError, "", 0},
	}
	for _, tt := range tests {
		for _, provider := range []string{usecase.ProviderGitHub, usecase.ProviderGoogle} {
			t.Run(tt.name+"/"+provider, func(t *testing.T) {
				limiter, service := tt.limiter, &countingFinisher{}
				mux := providerMux(ProviderDeps{Service: service, Limiter: &limiter})

				rec := serveGet(mux, "/auth/"+provider+"/callback?state=s&code=c")
				if rec.Code != tt.status || rec.Header().Get("Retry-After") != tt.retryAfter {
					t.Fatalf("got %d with Retry-After %q, want %d with %q",
						rec.Code, rec.Header().Get("Retry-After"), tt.status, tt.retryAfter)
				}
				if service.calls != tt.calls {
					t.Fatalf("use case calls = %d, want %d", service.calls, tt.calls)
				}
				// One bucket per address, whichever the provider.
				if len(limiter.keys) != 1 || limiter.keys[0] != "oauth-callback-ip:192.0.2.1" {
					t.Fatalf("limiter keys = %q", limiter.keys)
				}
			})
		}
	}
}

func TestStart_NotRateLimited(t *testing.T) {
	limiter := &recordingLimiter{}
	mux := providerMux(ProviderDeps{Service: &countingFinisher{}, Limiter: limiter})
	for _, provider := range []string{usecase.ProviderGitHub, usecase.ProviderGoogle} {
		if rec := serveGet(mux, "/auth/"+provider); rec.Code != http.StatusFound {
			t.Fatalf("GET /auth/%s = %d, want 302", provider, rec.Code)
		}
	}
	if len(limiter.keys) != 0 {
		t.Fatalf("the start routes asked the limiter: %q", limiter.keys)
	}
}

// Forgetting the limiter must fail the request, never lift the limit.
func TestCallback_MissingLimiterNeverReachesUseCase(t *testing.T) {
	service := &countingFinisher{}
	mux := providerMux(ProviderDeps{Service: service})
	func() {
		// The router's recover middleware turns this panic into a 500.
		defer func() { _ = recover() }()
		serveGet(mux, "/auth/github/callback?state=s&code=c")
	}()
	if service.calls != 0 {
		t.Fatalf("use case calls = %d without a limiter, want 0", service.calls)
	}
}
