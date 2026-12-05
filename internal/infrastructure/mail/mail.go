// Package mail holds Mailer adapters: SMTP (Mailpit locally) and Resend.
//
// Adapters never log message bodies, recipients or API keys.
package mail

import (
	"fmt"
	"strings"

	"github.com/s09z/go-members-blog/internal/auth/usecase"
)

// Message is the use case's message type, aliased so adapters satisfy
// usecase.Mailer exactly.
type Message = usecase.Message

// checkHeaders rejects CR/LF in header values (header injection).
func checkHeaders(m Message) error {
	if strings.ContainsAny(m.To+m.Subject, "\r\n") {
		return fmt.Errorf("invalid message: line break in header")
	}
	return nil
}
