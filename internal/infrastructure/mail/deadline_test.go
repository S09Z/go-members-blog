package mail_test

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/s09z/go-members-blog/internal/infrastructure/mail"
)

// stalledSMTP accepts one connection, greets and answers as told, then falls
// silent while keeping the connection open.
func stalledSMTP(t *testing.T, greet bool, silentAfter string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	t.Cleanup(func() { close(done); _ = ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		if greet {
			_, _ = c.Write([]byte("220 sink ESMTP\r\n"))
			r := bufio.NewReader(c)
			for {
				line, err := r.ReadString('\n')
				if err != nil || strings.HasPrefix(strings.ToUpper(line), silentAfter) {
					break
				}
				if strings.HasPrefix(strings.ToUpper(line), "DATA") {
					_, _ = c.Write([]byte("354 go\r\n"))
					for err == nil && line != ".\r\n" { // take the message, never answer it
						line, err = r.ReadString('\n')
					}
					break
				}
				_, _ = c.Write([]byte("250 ok\r\n"))
			}
		}
		<-done
	}()
	return ln.Addr().String()
}

// wantPromptFailure runs send with a short deadline and expects it to give up.
func wantPromptFailure(t *testing.T, send func(context.Context) error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- send(ctx) }()
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("send succeeded against a silent server")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("send ignored the context deadline")
	}
}

func TestSMTP_HonoursContextDeadline(t *testing.T) {
	tests := []struct {
		name        string
		greet       bool
		silentAfter string
	}{
		{"no greeting", false, ""},
		{"silent after the sender", true, "MAIL"},
		{"silent after the message", true, "QUIT"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			addr := stalledSMTP(t, tt.greet, tt.silentAfter)
			s := mail.SMTP{Addr: addr, From: "blog@example.com", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
			wantPromptFailure(t, func(ctx context.Context) error {
				return s.Send(ctx, mail.Message{To: "ann@example.com", Subject: "s", TextBody: "b"})
			})
		})
	}
}

func TestResend_HonoursContextDeadline(t *testing.T) {
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-done }))
	defer srv.Close()
	defer close(done) // runs first, so Close does not wait for the handler
	r := mail.Resend{APIKey: "k", From: "blog@example.com", BaseURL: srv.URL, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	wantPromptFailure(t, func(ctx context.Context) error {
		return r.Send(ctx, mail.Message{To: "ann@example.com", Subject: "s", TextBody: "b"})
	})
}
