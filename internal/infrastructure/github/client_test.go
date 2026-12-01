package github

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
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
