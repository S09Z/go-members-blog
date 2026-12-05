// Package google is the hand-written Google sign-in adapter: the OAuth 2.0
// authorization code flow with PKCE, and OpenID Connect ID token verification.
package google

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/s09z/go-members-blog/internal/auth/usecase"
	"github.com/s09z/go-members-blog/internal/infrastructure/oauth"
)

// Public Google endpoints; tests point the Client at a fake instead.
const (
	DefaultAuthBaseURL  = "https://accounts.google.com"
	DefaultTokenBaseURL = "https://oauth2.googleapis.com" //nolint:gosec // a public URL, not a credential
	DefaultCertsBaseURL = "https://www.googleapis.com"
)

const (
	callbackPath     = "/auth/google/callback"
	scope            = "openid email"
	maxResponseBytes = 1 << 20
	// noncePrefix separates the nonce hash from the PKCE challenge, which
	// hashes the bare verifier.
	noncePrefix = "google-oidc-nonce:"
)

// Client talks to Google's OAuth and OpenID Connect endpoints. Its errors never
// carry the code, the verifier, a token, the client secret or a response body.
type Client struct {
	AuthBaseURL  string // authorization page
	TokenBaseURL string // token endpoint
	CertsBaseURL string // signing keys (JWKS)

	clientID     string
	clientSecret string
	redirectURI  string
	clock        usecase.Clock
	http         *http.Client
}

// NewClient returns a Client for one OAuth client. appBaseURL is this site's
// configured BASE_URL (never a request host); the redirect URI is built from it.
func NewClient(clientID, clientSecret, appBaseURL string, clock usecase.Clock) *Client {
	return &Client{
		AuthBaseURL:  DefaultAuthBaseURL,
		TokenBaseURL: DefaultTokenBaseURL,
		CertsBaseURL: DefaultCertsBaseURL,
		clientID:     clientID,
		clientSecret: clientSecret,
		redirectURI:  strings.TrimRight(appBaseURL, "/") + callbackPath,
		clock:        clock,
		http: &http.Client{
			Timeout: 10 * time.Second,
			// A followed 307/308 would resend the client secret elsewhere.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Begin starts one sign-in attempt: fresh state and PKCE verifier, plus the
// URL to send the browser to. The caller must keep both for the callback.
func (c *Client) Begin() (authorizeURL, state, verifier string, err error) {
	if state, err = oauth.NewState(); err != nil {
		return "", "", "", fmt.Errorf("new oauth state: %w", err)
	}
	if verifier, err = oauth.NewVerifier(); err != nil {
		return "", "", "", fmt.Errorf("new pkce verifier: %w", err)
	}
	return c.AuthorizeURL(state, oauth.Challenge(verifier), nonceFor(verifier)), state, verifier, nil
}

// AuthorizeURL builds the Google authorization URL with an S256 PKCE challenge
// and the nonce the ID token must repeat.
func (c *Client) AuthorizeURL(state, challenge, nonce string) string {
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {c.clientID},
		"redirect_uri":          {c.redirectURI},
		"scope":                 {scope},
		"state":                 {state},
		"nonce":                 {nonce},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}
	return c.AuthBaseURL + "/o/oauth2/v2/auth?" + q.Encode()
}

// nonceFor derives an attempt's OpenID Connect nonce from its PKCE verifier, so
// the callback can recompute it without storing a second value. It travels in
// the authorization URL, and the hash does not give the verifier away.
func nonceFor(verifier string) string {
	sum := sha256.Sum256([]byte(noncePrefix + verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// Exchange trades an authorization code and its PKCE verifier for an ID token,
// which Profile must verify before anything in it is believed. The access token
// Google also returns is not needed and is dropped.
func (c *Client) Exchange(ctx context.Context, code, verifier string) (string, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"client_id":     {c.clientID},
		"client_secret": {c.clientSecret},
		"redirect_uri":  {c.redirectURI},
		"code_verifier": {verifier},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.TokenBaseURL+"/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("build google token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	var out struct {
		IDToken string `json:"id_token"`
		Error   string `json:"error"`
	}
	if err := c.doJSON(req, &out); err != nil {
		return "", fmt.Errorf("request google token: %w", err)
	}
	if out.Error != "" {
		return "", errors.New("request google token: grant rejected")
	}
	if out.IDToken == "" {
		return "", errors.New("request google token: no ID token in response")
	}
	return out.IDToken, nil
}

// doJSON sends req and decodes the JSON body of a 200 answer into out.
func (c *Client) doJSON(req *http.Request, out any) error {
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("send request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(out); err != nil {
		// The decoder's message can quote the body, so it is not wrapped.
		return errors.New("invalid JSON in response")
	}
	return nil
}
