package memberhttp

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	delivery "github.com/s09z/go-members-blog/internal/delivery/http"
	"github.com/s09z/go-members-blog/internal/delivery/http/httperr"
)

// A mail server reply can quote the recipient, so a failed verification mail
// must be logged by error type only, never with its text.
func TestResend_LogsSendFailureByTypeOnly(t *testing.T) {
	var logs bytes.Buffer
	l := slog.New(slog.NewTextHandler(&logs, nil))
	svc := &fakeService{err: errors.New("send mail: recipient: 550 alice@example.com unknown")}
	h := New(Deps{Service: svc, Errors: httperr.New(l), Logger: l, Limiter: fakeLimiter{allow: true}})
	mux := http.NewServeMux()
	h.Register(mux)

	r := httptest.NewRequest(http.MethodPost, "/account/resend-verification", nil)
	r.RemoteAddr = "9.9.9.9:1"
	r = r.WithContext(delivery.WithViewer(r.Context(), newMember(false)))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, r)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
	}
	got := logs.String()
	if !strings.Contains(got, "resend verification") {
		t.Fatalf("failure not logged: %q", got)
	}
	if strings.Contains(got, "alice@example.com") {
		t.Errorf("log contains the address: %q", got)
	}
}
