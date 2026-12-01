package mail

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"
)

const defaultResendURL = "https://api.resend.com"

// Resend sends mail through the Resend HTTP API.
type Resend struct {
	APIKey     string
	From       string
	BaseURL    string       // defaults to https://api.resend.com
	HTTPClient *http.Client // defaults to a client with a 10 s timeout
	Log        *slog.Logger // optional; defaults to slog.Default()
}

var defaultClient = &http.Client{Timeout: 10 * time.Second}

// Send delivers m. Errors carry only the status code, never the body or key.
func (r Resend) Send(ctx context.Context, m Message) error {
	if err := checkHeaders(m); err != nil {
		return err
	}
	payload, err := json.Marshal(map[string]any{
		"from": r.From, "to": []string{m.To}, "subject": m.Subject, "text": m.TextBody,
	})
	if err != nil {
		return fmt.Errorf("encode resend request: %w", err)
	}
	base := r.BaseURL
	if base == "" {
		base = defaultResendURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/emails", bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("build resend request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+r.APIKey)
	req.Header.Set("Content-Type", "application/json")

	client := r.HTTPClient
	if client == nil {
		client = defaultClient
	}
	log := r.Log
	if log == nil {
		log = slog.Default()
	}
	resp, err := client.Do(req)
	if err != nil {
		// err may embed the URL but never the key or body.
		log.Error("resend send failed", "recipients", 1, "error_type", fmt.Sprintf("%T", err))
		return fmt.Errorf("send resend mail: request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		log.Error("resend send failed", "recipients", 1, "status", resp.StatusCode)
		return fmt.Errorf("send resend mail: status %d", resp.StatusCode)
	}
	return nil
}
