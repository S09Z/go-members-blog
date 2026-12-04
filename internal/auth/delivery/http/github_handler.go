package authhttp

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/s09z/go-members-blog/internal/delivery/http/httperr"
)

const (
	oauthCookieName = "oauth_github"
	oauthCookieTTL  = 10 * time.Minute
)

// GitHubStarter creates the redirect, state and PKCE verifier of one attempt.
type GitHubStarter interface {
	Begin() (authorizeURL, state, verifier string, err error)
}

// GitHubFinisher is what the callback needs from the auth use cases.
type GitHubFinisher interface {
	FinishGitHub(ctx context.Context, state, cookieState, code, verifier string) (string, error)
}

// GitHubDeps are the GitHubHandler's dependencies.
type GitHubDeps struct {
	Provider GitHubStarter
	Service  GitHubFinisher
	Errors   *httperr.Renderer
}

// GitHubHandler serves the GitHub sign-in start and callback routes.
type GitHubHandler struct {
	GitHubDeps
}

// NewGitHubHandler returns a GitHubHandler.
func NewGitHubHandler(d GitHubDeps) *GitHubHandler { return &GitHubHandler{GitHubDeps: d} }

// Register mounts the GitHub routes.
func (h *GitHubHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /auth/github", h.start)
	mux.HandleFunc("GET /auth/github/callback", h.callback)
}

func (h *GitHubHandler) start(w http.ResponseWriter, r *http.Request) {
	authorizeURL, state, verifier, err := h.Provider.Begin()
	if err != nil {
		h.Errors.Render(w, r, err)
		return
	}
	// Both values are base64url, so "." cannot occur inside either.
	http.SetCookie(w, oauthCookie(state+"."+verifier, int(oauthCookieTTL/time.Second)))
	http.Redirect(w, r, authorizeURL, http.StatusFound)
}

func (h *GitHubHandler) callback(w http.ResponseWriter, r *http.Request) {
	// The cookie is single-use: clear it first so every outcome does.
	http.SetCookie(w, oauthCookie("", -1))

	// A missing or malformed cookie leaves these empty, which is rejected.
	var cookieState, verifier string
	if c, err := r.Cookie(oauthCookieName); err == nil {
		cookieState, verifier, _ = strings.Cut(c.Value, ".")
	}
	q := r.URL.Query()
	if _, err := h.Service.FinishGitHub(r.Context(), q.Get("state"), cookieState, q.Get("code"), verifier); err != nil {
		h.Errors.Render(w, r, err)
		return
	}
	// Placeholder: no session yet, and the routes are not mounted until the
	// task that creates one. The access token is deliberately discarded.
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, "github token ok")
}

// oauthCookie builds the state cookie; maxAge -1 clears it. Set and clear use
// the same attributes.
func oauthCookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name: oauthCookieName, Value: value, Path: "/auth/github", MaxAge: maxAge,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	}
}
