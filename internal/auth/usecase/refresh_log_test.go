package usecase

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"testing"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
)

// captureLog sends what the service logs from now on into the buffer.
func (e *env) captureLog() *bytes.Buffer {
	var buf bytes.Buffer
	e.svc.log = slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	return &buf
}

// wantOneRecord checks that exactly one record was logged, at level, with the
// member and family and nothing else.
func wantOneRecord(t *testing.T, logged, level string, row authdomain.RefreshToken) {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(logged), "\n")
	if len(lines) != 1 {
		t.Fatalf("logged %d records, want 1: %q", len(lines), logged)
	}
	var record map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &record); err != nil {
		t.Fatalf("parse record %q: %v", logged, err)
	}
	keys := slices.Sorted(maps.Keys(record))
	if want := []string{"family_id", "level", "member_id", "msg", "time"}; !slices.Equal(keys, want) {
		t.Fatalf("fields = %v, want %v", keys, want)
	}
	if record["level"] != level || record["member_id"] != row.MemberID || record["family_id"] != row.FamilyID {
		t.Fatalf("record = %v, want %s for member %s, family %s", record, level, row.MemberID, row.FamilyID)
	}
}

// wantNoSecrets checks that no raw token, token hash or email was logged.
func wantNoSecrets(t *testing.T, logged string, tokens ...Tokens) {
	t.Helper()
	secrets := []string{"a@x.com"}
	for _, tok := range tokens {
		for _, raw := range []string{tok.Session, tok.Refresh} {
			if raw == "" {
				continue
			}
			hash := authdomain.HashToken(raw)
			secrets = append(secrets, raw, hex.EncodeToString(hash), base64.StdEncoding.EncodeToString(hash),
				base64.RawURLEncoding.EncodeToString(hash))
		}
	}
	for i, secret := range secrets {
		if strings.Contains(logged, secret) {
			t.Fatalf("secret %d appears in the log", i)
		}
	}
}

func TestRefresh_LogsRevocationForReuse(t *testing.T) {
	tests := []struct {
		name string
		// reused returns the token whose presentation is reuse.
		reused func(t *testing.T, e *env, held Tokens, lost Renewal) string
	}{
		{"used token whose successor was used", func(t *testing.T, e *env, held Tokens, lost Renewal) string {
			e.mustRefresh(t, lost.Tokens.Refresh)
			return held.Refresh
		}},
		{"superseded token", func(t *testing.T, e *env, held Tokens, lost Renewal) string {
			e.mustRefresh(t, held.Refresh)
			return lost.Tokens.Refresh
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, held, lost := lostResponse(t)
			row := e.refreshRow(t, held.Refresh)
			raw := tt.reused(t, e, held, lost)
			logged := e.captureLog()

			e.wantNoRefresh(t, raw)

			wantOneRecord(t, logged.String(), "WARN", row)
			wantNoSecrets(t, logged.String(), held, lost.Tokens)
		})
	}
}

func TestRefresh_LogsRecovery(t *testing.T) {
	e, held, lost := lostResponse(t)
	logged := e.captureLog()

	r := e.mustRefresh(t, held.Refresh)

	wantOneRecord(t, logged.String(), "INFO", e.refreshRow(t, held.Refresh))
	wantNoSecrets(t, logged.String(), held, lost.Tokens, r.Tokens)
}

func TestRefresh_LogsNothingOtherwise(t *testing.T) {
	tests := []struct {
		name    string
		present func(t *testing.T, e *env, held Tokens, lost Renewal) string
	}{
		{"rotation", func(_ *testing.T, _ *env, _ Tokens, lost Renewal) string { return lost.Tokens.Refresh }},
		{"within the grace period", func(t *testing.T, e *env, held Tokens, _ Renewal) string {
			e.mustRefresh(t, held.Refresh)
			return held.Refresh
		}},
		{"unknown token", func(*testing.T, *env, Tokens, Renewal) string { return "unknown" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, held, lost := lostResponse(t)
			raw := tt.present(t, e, held, lost)
			logged := e.captureLog()

			_, _ = e.svc.Refresh(context.Background(), raw)

			if logged.Len() != 0 {
				t.Fatalf("logged %q, want nothing", logged)
			}
		})
	}
}

// Nothing is claimed to have happened when the transaction did not commit.
func TestRefresh_LogsNothingWhenTheTransactionFails(t *testing.T) {
	tests := []struct {
		name     string
		reuse    bool // the successor was used, so the old token is revoked
		sabotage func(*env)
	}{
		{"revocation fails", true, func(e *env) { e.refresh.deleteErr = errBoom }},
		{"revocation does not commit", true, func(e *env) { e.tx.commitErr = errBoom }},
		{"recovery fails", false, func(e *env) { e.refresh.successorErr = errBoom }},
		{"recovery does not commit", false, func(e *env) { e.tx.commitErr = errBoom }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, held, lost := lostResponse(t)
			if tt.reuse {
				e.mustRefresh(t, lost.Tokens.Refresh)
				e.clock.t = e.clock.t.Add(beyondGrace)
			}
			tt.sabotage(e)
			logged := e.captureLog()

			if _, err := e.svc.Refresh(context.Background(), held.Refresh); !errors.Is(err, errBoom) {
				t.Fatalf("err = %v, want the failure", err)
			}

			if logged.Len() != 0 {
				t.Fatalf("logged %q, want nothing", logged)
			}
		})
	}
}
