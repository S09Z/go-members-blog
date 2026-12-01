package memberhttp

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	delivery "github.com/s09z/go-members-blog/internal/delivery/http"
	"github.com/s09z/go-members-blog/internal/delivery/http/httperr"
	member "github.com/s09z/go-members-blog/internal/member/domain"
)

type fakeService struct {
	err   error
	calls []uuid.UUID
}

func (f *fakeService) ResendVerification(_ context.Context, id uuid.UUID) error {
	f.calls = append(f.calls, id)
	return f.err
}

type fakeLimiter struct{ allow bool }

func (l fakeLimiter) Allow(context.Context, string, int, time.Duration) (bool, error) {
	return l.allow, nil
}

var memberID = uuid.MustParse("11111111-1111-1111-1111-111111111111")

func newMember(verified bool) *member.Member {
	m := &member.Member{ID: memberID.String(), Email: "alice@example.com", Name: "alice", Tier: member.TierFree}
	if verified {
		now := time.Now()
		m.EmailVerifiedAt = &now
	}
	return m
}

func serve(t *testing.T, svc *fakeService, allow bool, method, path string, m *member.Member) *httptest.ResponseRecorder {
	t.Helper()
	l := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := New(Deps{Service: svc, Errors: httperr.New(l), Logger: l, Limiter: fakeLimiter{allow: allow}})
	mux := http.NewServeMux()
	h.Register(mux)
	r := httptest.NewRequest(method, path, nil)
	r.RemoteAddr = "9.9.9.9:1"
	if m != nil {
		r = r.WithContext(delivery.WithViewer(r.Context(), m))
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, r)
	return rec
}

func TestAccount_RedirectsAnonymousToSignIn(t *testing.T) {
	rec := serve(t, &fakeService{}, true, http.MethodGet, "/account", nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/signin" {
		t.Fatalf("got %d -> %q, want 303 -> /signin", rec.Code, rec.Header().Get("Location"))
	}
}

func TestAccount_ShowsVerificationStatus(t *testing.T) {
	tests := []struct {
		name     string
		verified bool
		want     []string
		not      []string
	}{
		{"unverified", false, []string{"alice@example.com", "Verify your email", "/account/resend-verification", "/signout"}, []string{"Email verified"}},
		{"verified", true, []string{"alice@example.com", "Email verified", "/signout"}, []string{"Verify your email", "/account/resend-verification"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := serve(t, &fakeService{}, true, http.MethodGet, "/account", newMember(tc.verified))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d", rec.Code)
			}
			body := rec.Body.String()
			for _, s := range tc.want {
				if !strings.Contains(body, s) {
					t.Errorf("body missing %q", s)
				}
			}
			for _, s := range tc.not {
				if strings.Contains(body, s) {
					t.Errorf("body unexpectedly contains %q", s)
				}
			}
		})
	}
}

func TestAccount_ShowsResentNotice(t *testing.T) {
	rec := serve(t, &fakeService{}, true, http.MethodGet, "/account?resent=1", newMember(false))
	if !strings.Contains(rec.Body.String(), "we sent a new verification link") {
		t.Fatalf("notice missing: %s", rec.Body.String())
	}
}

func TestResend_AnonymousRedirectsAndSendsNothing(t *testing.T) {
	svc := &fakeService{}
	rec := serve(t, svc, true, http.MethodPost, "/account/resend-verification", nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/signin" || len(svc.calls) != 0 {
		t.Fatalf("got %d -> %q, calls %v", rec.Code, rec.Header().Get("Location"), svc.calls)
	}
}

func TestResend_UsesSessionMemberAndRedirects(t *testing.T) {
	for _, tc := range []struct {
		name     string
		verified bool
		err      error
	}{
		{"unverified", false, nil},
		{"already verified", true, nil},
		{"service error is hidden", false, errors.New("smtp down")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeService{err: tc.err}
			rec := serve(t, svc, true, http.MethodPost, "/account/resend-verification", newMember(tc.verified))
			if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/account?resent=1" {
				t.Fatalf("got %d -> %q", rec.Code, rec.Header().Get("Location"))
			}
			if len(svc.calls) != 1 || svc.calls[0] != memberID {
				t.Fatalf("calls = %v, want [%v]", svc.calls, memberID)
			}
		})
	}
}

func TestResend_RateLimited(t *testing.T) {
	svc := &fakeService{}
	rec := serve(t, svc, false, http.MethodPost, "/account/resend-verification", newMember(false))
	if rec.Code != http.StatusTooManyRequests || len(svc.calls) != 0 {
		t.Fatalf("got %d, calls %v", rec.Code, svc.calls)
	}
}
