package mail_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/s09z/go-members-blog/internal/infrastructure/mail"
)

func TestResend_PostsJSONWithBearerKey(t *testing.T) {
	var gotAuth, gotPath, gotMethod string
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotPath, gotMethod = r.Header.Get("Authorization"), r.URL.Path, r.Method
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	r := mail.Resend{APIKey: "test-key", From: "blog@example.com", BaseURL: srv.URL}
	err := r.Send(context.Background(), mail.Message{To: "ann@example.com", Subject: "Hi", TextBody: "hello"})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/emails" || gotAuth != "Bearer test-key" {
		t.Errorf("method=%s path=%s auth=%s", gotMethod, gotPath, gotAuth)
	}
	to, _ := body["to"].([]any)
	if len(to) != 1 || to[0] != "ann@example.com" || body["subject"] != "Hi" || body["text"] != "hello" || body["from"] != "blog@example.com" {
		t.Errorf("body = %v", body)
	}
}

func TestResend_ErrorDoesNotLeakKeyOrBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusUnprocessableEntity)
	}))
	defer srv.Close()
	var logs bytes.Buffer
	r := mail.Resend{APIKey: "SECRET-KEY", From: "blog@example.com", BaseURL: srv.URL, Log: slog.New(slog.NewTextHandler(&logs, nil))}

	err := r.Send(context.Background(), mail.Message{To: "ann@example.com", Subject: "s", TextBody: "SECRET-TOKEN"})
	if err == nil {
		t.Fatal("expected error on 422")
	}
	for _, s := range []string{err.Error(), logs.String()} {
		for _, bad := range []string{"SECRET-KEY", "SECRET-TOKEN", "ann@example.com"} {
			if strings.Contains(s, bad) {
				t.Errorf("leaked %q in %q", bad, s)
			}
		}
	}
}
