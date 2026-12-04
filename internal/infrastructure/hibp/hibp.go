// Package hibp checks passwords against Have I Been Pwned using the
// k-anonymity range API: only the first 5 hex chars of the SHA-1 leave the process.
package hibp

import (
	"bufio"
	"context"
	"crypto/sha1" //nolint:gosec // HIBP's range API is defined over SHA-1; not used for security here.
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// DefaultBaseURL is the public range endpoint.
const DefaultBaseURL = "https://api.pwnedpasswords.com/range/"

// Client queries the HIBP range API.
type Client struct {
	baseURL string
	http    *http.Client
}

// New returns a Client for baseURL (use DefaultBaseURL in production).
func New(baseURL string) *Client {
	return &Client{baseURL: baseURL, http: &http.Client{Timeout: 2 * time.Second}}
}

// IsBreached reports whether password appears in a known breach. On network
// failure, timeout or a non-200 response it returns (false, err); the caller
// decides whether to fail open.
func (c *Client) IsBreached(ctx context.Context, password string) (bool, error) {
	sum := sha1.Sum([]byte(password)) //nolint:gosec // see import comment
	full := strings.ToUpper(hex.EncodeToString(sum[:]))
	prefix, suffix := full[:5], full[5:]

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+prefix, nil)
	if err != nil {
		return false, fmt.Errorf("build hibp request: %w", redact(withoutURL(err), prefix))
	}
	req.Header.Set("Add-Padding", "true")

	resp, err := c.http.Do(req)
	if err != nil {
		return false, fmt.Errorf("query hibp: %w", redact(withoutURL(err), prefix))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("query hibp: status %d", resp.StatusCode)
	}

	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		got, count, ok := strings.Cut(strings.TrimSpace(sc.Text()), ":")
		if !ok || !strings.EqualFold(got, suffix) {
			continue
		}
		// Padding entries carry a count of 0 and are not real breaches.
		return strings.TrimSpace(count) != "0", nil
	}
	if err := sc.Err(); err != nil {
		return false, fmt.Errorf("read hibp response: %w", err)
	}
	return false, nil
}

// withoutURL drops the *url.Error wrapper, whose message holds the request URL
// and so the password's hash prefix. Callers log these errors.
func withoutURL(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Err
	}
	return err
}

// redactedError replaces an error's message while keeping it as the cause.
type redactedError struct {
	msg   string
	cause error
}

func (e *redactedError) Error() string { return e.msg }

func (e *redactedError) Unwrap() error { return e.cause }

// redact removes prefix, in any case, from err's message. Some causes quote
// parts of the URL, such as a bad port or an unparsable redirect Location.
func redact(err error, prefix string) error {
	re := regexp.MustCompile("(?i)" + regexp.QuoteMeta(prefix))
	return &redactedError{msg: re.ReplaceAllLiteralString(err.Error(), "[redacted]"), cause: err}
}
