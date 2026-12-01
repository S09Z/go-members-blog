package mail_test

import (
	"bufio"
	"bytes"
	"context"
	"log/slog"
	"net"
	"strings"
	"testing"

	"github.com/s09z/go-members-blog/internal/infrastructure/mail"
)

// smtpSink is a minimal SMTP server that records the DATA section.
func smtpSink(t *testing.T) (addr string, data <-chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	ch := make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		r := bufio.NewReader(c)
		w := func(s string) { _, _ = c.Write([]byte(s + "\r\n")) }
		w("220 sink ESMTP")
		var body bytes.Buffer
		inData := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			if inData {
				if line == "." {
					inData = false
					ch <- body.String()
					w("250 ok")
					continue
				}
				body.WriteString(line + "\n")
				continue
			}
			switch cmd := strings.ToUpper(line); {
			case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
				w("250 sink")
			case strings.HasPrefix(cmd, "DATA"):
				inData = true
				w("354 go")
			case strings.HasPrefix(cmd, "QUIT"):
				w("221 bye")
				return
			default:
				w("250 ok")
			}
		}
	}()
	return ln.Addr().String(), ch
}

func TestSMTP_BuildsMessageWithoutLoggingBody(t *testing.T) {
	addr, data := smtpSink(t)
	var logs bytes.Buffer
	s := mail.SMTP{Addr: addr, From: "blog@example.com", Log: slog.New(slog.NewTextHandler(&logs, nil))}

	const secret = "SECRET-TOKEN-abc123"
	err := s.Send(context.Background(), mail.Message{
		To: "ann@example.com", Subject: "Verify your email", TextBody: "Link: https://x/verify?token=" + secret,
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	got := <-data
	for _, want := range []string{"From: blog@example.com", "To: ann@example.com", "Subject: Verify your email", "text/plain", secret} {
		if !strings.Contains(got, want) {
			t.Errorf("message missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(logs.String(), secret) {
		t.Errorf("log leaked body: %s", logs.String())
	}
}

func TestSMTP_FailureLogsNoBody(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	_ = ln.Close() // nothing listening
	var logs bytes.Buffer
	s := mail.SMTP{Addr: addr, From: "blog@example.com", Log: slog.New(slog.NewTextHandler(&logs, nil))}

	err := s.Send(context.Background(), mail.Message{To: "ann@example.com", Subject: "s", TextBody: "SECRET-TOKEN"})
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(logs.String(), "SECRET-TOKEN") || strings.Contains(logs.String(), "ann@example.com") {
		t.Errorf("log leaked body or address: %s", logs.String())
	}
}

func TestSMTP_RejectsHeaderInjection(t *testing.T) {
	s := mail.SMTP{Addr: "127.0.0.1:1", From: "blog@example.com"}
	for _, m := range []mail.Message{
		{To: "a@example.com\r\nBcc: evil@example.com", Subject: "s", TextBody: "b"},
		{To: "a@example.com", Subject: "s\r\nBcc: evil@example.com", TextBody: "b"},
	} {
		if err := s.Send(context.Background(), m); err == nil {
			t.Errorf("expected rejection for %+v", m)
		}
	}
}

func TestFake_RecordsMessages(t *testing.T) {
	f := &mail.Fake{}
	_ = f.Send(context.Background(), mail.Message{To: "a@example.com", Subject: "s", TextBody: "b"})
	if got := f.Sent(); len(got) != 1 || got[0].To != "a@example.com" {
		t.Fatalf("Sent() = %+v", got)
	}
}
