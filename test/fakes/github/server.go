// Package githubfake is a stand-in for the GitHub OAuth endpoints in tests.
package githubfake

import (
	"encoding/json"
	"net/http"
	"sync"
)

// Server answers the token exchange. Set the fields before serving requests.
type Server struct {
	Code     string // the only authorization code accepted, and only once
	Verifier string // the PKCE verifier that must accompany Code
	Token    string // the access token returned for that pair

	mu       sync.Mutex
	requests int
	used     bool
}

// Handler serves POST /login/oauth/access_token.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /login/oauth/access_token", s.accessToken)
	return mux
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
