package mail

import (
	"context"
	"sync"

	"github.com/s09z/go-members-blog/internal/auth/usecase"
)

// Fake is an in-memory Mailer that records messages, for tests.
type Fake struct {
	mu   sync.Mutex
	sent []Message
}

// Send records m.
func (f *Fake) Send(_ context.Context, m Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, m)
	return nil
}

// Sent returns a copy of the recorded messages.
func (f *Fake) Sent() []Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Message(nil), f.sent...)
}

// Compile-time checks that every adapter satisfies the use case port.
var (
	_ usecase.Mailer = SMTP{}
	_ usecase.Mailer = Resend{}
	_ usecase.Mailer = (*Fake)(nil)
)
