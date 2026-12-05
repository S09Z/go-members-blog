package github

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/s09z/go-members-blog/internal/auth/usecase"
	githubfake "github.com/s09z/go-members-blog/test/fakes/github"
)

func TestNewClient_Defaults(t *testing.T) {
	c := NewClient("id", "secret", "https://blog.example/")
	if c.BaseURL != "https://github.com" || c.APIBaseURL != "https://api.github.com" {
		t.Fatalf("base URLs = %q, %q", c.BaseURL, c.APIBaseURL)
	}
	if c.redirectURI != "https://blog.example/auth/github/callback" {
		t.Fatalf("redirect URI = %q", c.redirectURI)
	}
	if c.http.Timeout != 10*time.Second {
		t.Fatalf("timeout = %v, want 10s", c.http.Timeout)
	}
}

func TestExchangeCode_SendsForm(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/login/oauth/access_token" || r.URL.RawQuery != "" {
			t.Errorf("request = %s %s", r.Method, r.URL)
		}
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept = %q", got)
		}
		want := map[string]string{
			"client_id": "id", "client_secret": "secret", "code": "the-code",
			"code_verifier": "the-verifier", "redirect_uri": "https://blog.example/cb",
		}
		for k, v := range want {
			if got := r.PostFormValue(k); got != v {
				t.Errorf("%s = %q, want %q", k, got, v)
			}
		}
		_, _ = io.WriteString(w, `{"access_token":"tok","token_type":"bearer"}`)
	}))
	defer srv.Close()

	c := NewClient("id", "secret", "https://blog.example")
	c.BaseURL = srv.URL
	got, err := c.ExchangeCode(context.Background(), "the-code", "the-verifier", "https://blog.example/cb")
	if err != nil || got != "tok" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestExchangeCode_ErrorsDoNotEchoSecretsOrBody(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{"error JSON", http.StatusOK, `{"error":"leaky-marker","error_description":"leaky-marker"}`},
		{"error alongside token", http.StatusOK, `{"error":"leaky-marker","access_token":"leaky-marker"}`},
		{"non-200", http.StatusBadRequest, `leaky-marker`},
		{"not JSON", http.StatusOK, `leaky-marker`},
		{"no token", http.StatusOK, `{"scope":"leaky-marker"}`},
		{"redirect is not followed", http.StatusTemporaryRedirect, `leaky-marker`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls++
				w.Header().Set("Location", "/elsewhere")
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			}))
			defer srv.Close()

			c := NewClient("id", "client-secret-value", "https://blog.example")
			c.BaseURL = srv.URL
			got, err := c.ExchangeCode(context.Background(), "code-value", "verifier-value", "https://blog.example/cb")
			if err == nil || got != "" {
				t.Fatalf("got %q, %v; want an error and no token", got, err)
			}
			if calls != 1 {
				t.Errorf("server got %d requests, want 1", calls)
			}
			// "invalid character 'l'" would be the JSON decoder quoting the body.
			for _, s := range []string{"leaky-marker", "invalid character", "client-secret-value", "code-value", "verifier-value"} {
				if strings.Contains(err.Error(), s) {
					t.Errorf("error %q contains %q", err, s)
				}
			}
		})
	}
}

// profileClient returns a Client whose API calls go to h.
func profileClient(t *testing.T, h http.Handler) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := NewClient("id", "secret", "https://blog.example")
	c.APIBaseURL = srv.URL
	return c
}

func TestProfile_PrimaryVerifiedEmail(t *testing.T) {
	tests := []struct {
		name      string
		emails    []githubfake.Email
		wantEmail string
	}{
		{"primary and verified", []githubfake.Email{
			{Email: "old@example.com", Verified: true},
			{Email: "main@example.com", Primary: true, Verified: true},
		}, "main@example.com"},
		// A verified secondary address must never stand in for the primary one.
		{"primary unverified", []githubfake.Email{
			{Email: "main@example.com", Primary: true},
			{Email: "old@example.com", Verified: true},
		}, ""},
		{"no primary", []githubfake.Email{{Email: "old@example.com", Verified: true}}, ""},
		{"primary without an address", []githubfake.Email{{Primary: true, Verified: true}}, ""},
		{"no emails", []githubfake.Email{}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &githubfake.Server{Token: "tok", UserID: 9007199254740993, Emails: tt.emails}
			c := profileClient(t, fake.Handler())

			got, err := c.Profile(context.Background(), "tok", "")
			if err != nil {
				t.Fatalf("Profile: %v", err)
			}
			want := usecase.ProviderProfile{
				Provider:       "github",
				ProviderUserID: "9007199254740993", // no float rounding
				Email:          tt.wantEmail,
				EmailVerified:  tt.wantEmail != "",
			}
			if got != want {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestProfile_SendsAuthorizedAPIRequests(t *testing.T) {
	var requests []string
	c := profileClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		if got := r.Header.Get("Authorization"); got != "Bearer tok" {
			t.Errorf("Authorization = %q", got)
		}
		if got := r.Header.Get("Accept"); got != "application/vnd.github+json" {
			t.Errorf("Accept = %q", got)
		}
		if r.URL.Path == "/user" {
			_, _ = io.WriteString(w, `{"id":7,"login":"reader"}`)
			return
		}
		_, _ = io.WriteString(w, `[]`)
	}))

	if _, err := c.Profile(context.Background(), "tok", ""); err != nil {
		t.Fatalf("Profile: %v", err)
	}
	want := "GET /user,GET /user/emails?per_page=100"
	if got := strings.Join(requests, ","); got != want {
		t.Fatalf("requests = %q, want %q", got, want)
	}
}

func TestProfile_RejectsWrongToken(t *testing.T) {
	fake := &githubfake.Server{Token: "tok", UserID: 7}
	c := profileClient(t, fake.Handler())
	if _, err := c.Profile(context.Background(), "other-token", ""); err == nil ||
		!strings.Contains(err.Error(), "status 401") {
		t.Fatalf("err = %v, want a 401 error", err)
	}
}

func TestProfile_ErrorsDoNotEchoTokenOrBody(t *testing.T) {
	const okUser, okEmails = `{"id":7}`, `[]`
	type reply struct {
		status int
		body   string
	}
	ok := func(body string) reply { return reply{http.StatusOK, body} }
	tests := []struct {
		name         string
		user, emails reply
	}{
		{"user non-200", reply{http.StatusUnauthorized, `leaky-marker`}, ok(okEmails)},
		{"user redirect is not followed", reply{http.StatusTemporaryRedirect, `leaky-marker`}, ok(okEmails)},
		{"user not JSON", ok(`leaky-marker`), ok(okEmails)},
		{"user without id", ok(`{"login":"leaky-marker"}`), ok(okEmails)},
		{"user id zero", ok(`{"id":0}`), ok(okEmails)},
		{"user id negative", ok(`{"id":-1}`), ok(okEmails)},
		{"user id not a number", ok(`{"id":"leaky-marker"}`), ok(okEmails)},
		{"user response over the cap", ok(`{"bio":"` + strings.Repeat("a", maxResponseBytes) + `","id":7}`), ok(okEmails)},
		{"emails non-200", ok(okUser), reply{http.StatusForbidden, `leaky-marker`}},
		{"emails not JSON", ok(okUser), ok(`leaky-marker`)},
		{"emails not a list", ok(okUser), ok(`{"message":"leaky-marker"}`)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := profileClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var rep reply
				switch r.URL.Path {
				case "/user":
					rep = tt.user
				case "/user/emails":
					rep = tt.emails
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
				}
				w.Header().Set("Location", "/elsewhere")
				w.WriteHeader(rep.status)
				_, _ = io.WriteString(w, rep.body)
			}))

			got, err := c.Profile(context.Background(), "token-value", "")
			if err == nil || got != (usecase.ProviderProfile{}) {
				t.Fatalf("got %+v, %v; want an error and an empty profile", got, err)
			}
			for _, s := range []string{"leaky-marker", "invalid character", "token-value"} {
				if strings.Contains(err.Error(), s) {
					t.Errorf("error %q contains %q", err, s)
				}
			}
		})
	}
}
