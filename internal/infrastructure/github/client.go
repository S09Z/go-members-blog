// Package github is the hand-written GitHub OAuth adapter.
package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/s09z/go-members-blog/internal/auth/usecase"
	"github.com/s09z/go-members-blog/internal/infrastructure/oauth"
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
	if state, err = oauth.NewState(); err != nil {
		return "", "", "", fmt.Errorf("new oauth state: %w", err)
	}
	if verifier, err = oauth.NewVerifier(); err != nil {
		return "", "", "", fmt.Errorf("new pkce verifier: %w", err)
	}
	return c.AuthorizeURL(state, oauth.Challenge(verifier), c.redirectURI), state, verifier, nil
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

// Profile reads the user id and primary verified email behind accessToken. An
// account without a verified primary email is not an error: the profile just
// carries no email. GitHub's token is not bound to the attempt, so the PKCE
// verifier is unused.
func (c *Client) Profile(ctx context.Context, accessToken, _ string) (usecase.ProviderProfile, error) {
	var user struct {
		ID int64 `json:"id"`
	}
	if err := c.apiGet(ctx, accessToken, "/user", &user); err != nil {
		return usecase.ProviderProfile{}, fmt.Errorf("request github user: %w", err)
	}
	if user.ID <= 0 {
		return usecase.ProviderProfile{}, errors.New("request github user: no user id in response")
	}
	var emails []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	// 100 is the largest page and far more addresses than an account holds.
	if err := c.apiGet(ctx, accessToken, "/user/emails?per_page=100", &emails); err != nil {
		return usecase.ProviderProfile{}, fmt.Errorf("request github emails: %w", err)
	}
	p := usecase.ProviderProfile{Provider: usecase.ProviderGitHub, ProviderUserID: strconv.FormatInt(user.ID, 10)}
	for _, e := range emails {
		if e.Primary && e.Verified && e.Email != "" {
			p.Email, p.EmailVerified = e.Email, true
			break
		}
	}
	return p, nil
}

// apiGet decodes the JSON answer of an authenticated REST API call into out.
func (c *Client) apiGet(ctx context.Context, accessToken, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.APIBaseURL+path, nil)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/vnd.github+json")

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
