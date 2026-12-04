package authhttp

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/s09z/go-members-blog/internal/auth/usecase"
	delivery "github.com/s09z/go-members-blog/internal/delivery/http"
	"github.com/s09z/go-members-blog/internal/delivery/http/httperr"
	"github.com/s09z/go-members-blog/internal/delivery/http/middleware"
)

const oauthCookieTTL = 10 * time.Minute

// ProviderStarter creates the redirect, state and PKCE verifier of one attempt.
type ProviderStarter interface {
	Begin() (authorizeURL, state, verifier string, err error)
}

// SignInFinisher is what the callback needs from the auth use cases.
type SignInFinisher interface {
	FinishSignIn(ctx context.Context, state, cookieState, code, verifier string) (usecase.Tokens, error)
}

// SignOuter revokes the sign-in that a pair of cookie values names.
type SignOuter interface {
	SignOut(ctx context.Context, rawSessionToken, rawRefreshToken string) error
}

// ProviderDeps are the ProviderHandler's dependencies.
type ProviderDeps struct {
	Provider ProviderStarter
	Service  SignInFinisher
	// Previous revokes the sign-in the browser already had, once the new one
	// has succeeded.
	Previous SignOuter
	Errors   *httperr.Renderer
	// Limiter rate limits the callback and is required: without one every
	// callback fails.
	Limiter    middleware.Limiter
	TrustProxy bool
}

// ProviderHandler serves the sign-in start and callback routes of one OAuth
// provider. Its paths and state cookie carry the provider's name, so one
// provider's attempt cannot be finished at another's callback.
type ProviderHandler struct {
	ProviderDeps
	name string
}

// NewProviderHandler returns the ProviderHandler of the named provider, which
// must be one of the usecase.Provider* names.
func NewProviderHandler(provider string, d ProviderDeps) *ProviderHandler {
	return &ProviderHandler{ProviderDeps: d, name: provider}
}

// Register mounts the provider's routes. Only the callback is rate limited: a
// limited request is answered before the use case or the provider is reached.
func (h *ProviderHandler) Register(mux *http.ServeMux) {
	limit := middleware.RateLimit(h.Limiter, delivery.GitHubCallbackRule(h.TrustProxy))
	mux.HandleFunc("GET /auth/"+h.name, h.start)
	mux.Handle("GET /auth/"+h.name+"/callback", limit(http.HandlerFunc(h.callback)))
}

func (h *ProviderHandler) start(w http.ResponseWriter, r *http.Request) {
	authorizeURL, state, verifier, err := h.Provider.Begin()
	if err != nil {
		h.Errors.Render(w, r, err)
		return
	}
	// Both values are base64url, so "." cannot occur inside either.
	http.SetCookie(w, h.stateCookie(state+"."+verifier, int(oauthCookieTTL/time.Second)))
	http.Redirect(w, r, authorizeURL, http.StatusFound)
}

func (h *ProviderHandler) callback(w http.ResponseWriter, r *http.Request) {
	// The cookie is single-use: clear it first so every outcome does.
	cleared := h.stateCookie("", -1)
	http.SetCookie(w, cleared)

	// A missing or malformed cookie leaves these empty, which is rejected.
	var cookieState, verifier string
	if c, err := r.Cookie(cleared.Name); err == nil {
		cookieState, verifier, _ = strings.Cut(c.Value, ".")
	}
	q := r.URL.Query()
	tokens, err := h.Service.FinishSignIn(r.Context(), q.Get("state"), cookieState, q.Get("code"), verifier)
	if err != nil {
		h.Errors.Render(w, r, err)
		return
	}
	if err := signOutCookies(r, h.Previous); err != nil {
		h.Errors.Render(w, r, err)
		return
	}
	middleware.SetAuthCookies(w, tokens)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// stateCookie builds the provider's state cookie; maxAge -1 clears it. Set and
// clear use the same attributes.
func (h *ProviderHandler) stateCookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name: "oauth_" + h.name, Value: value, Path: "/auth/" + h.name, MaxAge: maxAge,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	}
}
