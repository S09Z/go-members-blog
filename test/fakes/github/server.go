// Package githubfake is a stand-in for the GitHub OAuth endpoints in tests.
package githubfake

import (
	"encoding/json"
	"net/http"
	"sync"
)

// Email is one entry of GET /user/emails.
type Email struct {
	Email    string `json:"email"`
	Primary  bool   `json:"primary"`
	Verified bool   `json:"verified"`
}

// Server answers the token exchange and the profile calls. Set the fields
// before serving requests.
type Server struct {
	Code     string  // the only authorization code accepted, and only once
	Verifier string  // the PKCE verifier that must accompany Code
	Token    string  // the access token returned for that pair
	UserID   int64   // the id returned by GET /user
	Emails   []Email // the list returned by GET /user/emails

	mu       sync.Mutex
	requests int
	used     bool
}

// Handler serves POST /login/oauth/access_token, GET /user and
// GET /user/emails.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /login/oauth/access_token", s.accessToken)
	mux.HandleFunc("GET /user", s.api(func() any { return map[string]int64{"id": s.UserID} }))
	mux.HandleFunc("GET /user/emails", s.api(func() any { return s.Emails }))
	return mux
}

// api answers a REST API call, but only for the bearer token it issues.
func (s *Server) api(body func() any) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+s.Token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body())
	}
}

// Grant replaces the accepted code and verifier with those of a new attempt.
func (s *Server) Grant(code, verifier string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Code, s.Verifier, s.used = code, verifier, false
}

// TokenRequests reports how many token exchanges were attempted.
func (s *Server) TokenRequests() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests
}

func (s *Server) accessToken(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests++

	// Like GitHub, a rejected grant is a 200 carrying an error field.
	body := map[string]string{"error": "bad_verification_code"}
	if !s.used && r.PostFormValue("code") == s.Code && r.PostFormValue("code_verifier") == s.Verifier {
		s.used = true
		body = map[string]string{"access_token": s.Token, "token_type": "bearer"}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(body)
}
