package mail

import (
	"context"
	"fmt"
	"log/slog"
	"mime"
	"net/smtp"
	"strings"
)

// SMTP sends mail through an unauthenticated SMTP server (Mailpit locally).
type SMTP struct {
	Addr string // host:port
	From string
	Log  *slog.Logger // optional; defaults to slog.Default()
}

// Send delivers m. The context is not used by net/smtp, which has no
// cancellation support; the dial itself is bounded by the OS.
func (s SMTP) Send(_ context.Context, m Message) error {
	if err := checkHeaders(m); err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("From: " + s.From + "\r\n")
	b.WriteString("To: " + m.To + "\r\n")
	b.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", m.Subject) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n\r\n")
	b.WriteString(strings.ReplaceAll(strings.ReplaceAll(m.TextBody, "\r\n", "\n"), "\n", "\r\n"))

	if err := smtp.SendMail(s.Addr, nil, s.From, []string{m.To}, []byte(b.String())); err != nil {
		log := s.Log
		if log == nil {
			log = slog.Default()
		}
		log.Error("smtp send failed", "recipients", 1, "error_type", fmt.Sprintf("%T", err))
		return fmt.Errorf("send smtp mail: %w", err)
	}
	return nil
}
