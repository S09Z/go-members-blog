package authhttp

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// A mail server reply can quote the recipient, so a failed reset mail must be
// logged by error type only, never with its text.
func TestResetRequest_LogsSendFailureByTypeOnly(t *testing.T) {
	var logs bytes.Buffer
	e := newEnvWith(t, true, func(d *Deps) {
		d.Logger = slog.New(slog.NewTextHandler(&logs, nil))
	})
	e.svc.resetErr = errors.New("send mail: recipient: 550 victim@example.com unknown")

	rec := e.post("/reset", url.Values{"email": {"victim@example.com"}})

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	got := logs.String()
	if !strings.Contains(got, "request password reset") {
		t.Fatalf("failure not logged: %q", got)
	}
	if strings.Contains(got, "victim@example.com") {
		t.Errorf("log contains the address: %q", got)
	}
}
