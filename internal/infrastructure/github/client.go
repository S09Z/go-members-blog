package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Public GitHub endpoints; tests point the Client at a fake instead.
const (
	DefaultBaseURL    = "https://github.com"
	DefaultAPIBaseURL = "https://api.github.com"
)

const (
	callbackPath     = "/auth/github/callback"
	scope            = "read:user user:email"
	maxResponseBytes = 1 << 20
)

// Client talks to GitHub's OAuth endpoints. Its errors never carry the code,
// the verifier, the access token, the client secret or a response body.
type Client struct {
	BaseURL    string // authorize and token endpoints
	APIBaseURL string // REST API

	clientID     string
	clientSecret string
	redirectURI  string
	http         *http.Client
}

// NewClient returns a Client for one OAuth app. appBaseURL is this site's
// configured BASE_URL (never a request host); the redirect URI is built from it.
func NewClient(clientID, clientSecret, appBaseURL string) *Client {
	return &Client{
		BaseURL:      DefaultBaseURL,
		APIBaseURL:   DefaultAPIBaseURL,
		clientID:     clientID,
		clientSecret: clientSecret,
		redirectURI:  strings.TrimRight(appBaseURL, "/") + callbackPath,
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
	if state, err = NewState(); err != nil {
		return "", "", "", fmt.Errorf("new oauth state: %w", err)
	}
	if verifier, err = NewVerifier(); err != nil {
		return "", "", "", fmt.Errorf("new pkce verifier: %w", err)
	}
	return c.AuthorizeURL(state, Challenge(verifier), c.redirectURI), state, verifier, nil
}

// AuthorizeURL builds the GitHub authorization URL with an S256 PKCE challenge.
func (c *Client) AuthorizeURL(state, challenge, redirectURI string) string {
	q := url.Values{
		"client_id":             {c.clientID},
		"redirect_uri":          {redirectURI},
		"scope":                 {scope},
		"state":                 {state},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}
	return c.BaseURL + "/login/oauth/authorize?" + q.Encode()
}

// Exchange trades a code from this client's own redirect URI for an access token.
func (c *Client) Exchange(ctx context.Context, code, verifier string) (string, error) {
	return c.ExchangeCode(ctx, code, verifier, c.redirectURI)
}

// ExchangeCode trades an authorization code and its PKCE verifier for an access
// token. redirectURI must equal the one used in AuthorizeURL.
func (c *Client) ExchangeCode(ctx context.Context, code, verifier, redirectURI string) (string, error) {
	form := url.Values{
		"client_id":     {c.clientID},
		"client_secret": {c.clientSecret},
		"code":          {code},
		"code_verifier": {verifier},
		"redirect_uri":  {redirectURI},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.BaseURL+"/login/oauth/access_token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("build github token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("request github token: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("request github token: status %d", resp.StatusCode)
	}

	var out struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(&out); err != nil {
		// The decoder's message can quote the body, so it is not wrapped.
		return "", errors.New("decode github token response: invalid JSON")
	}
	// GitHub reports a rejected grant as a 200 with an error field.
	if out.Error != "" {
		return "", errors.New("request github token: grant rejected")
	}
	if out.AccessToken == "" {
		return "", errors.New("request github token: no access token in response")
	}
	return out.AccessToken, nil
}
