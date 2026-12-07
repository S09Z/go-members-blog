// Package authhttp is the HTTP delivery layer of email + password sign-in.
package authhttp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/a-h/templ"

	authviews "github.com/s09z/go-members-blog/internal/auth/delivery/http/views"
	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	"github.com/s09z/go-members-blog/internal/auth/usecase"
	delivery "github.com/s09z/go-members-blog/internal/delivery/http"
	"github.com/s09z/go-members-blog/internal/delivery/http/httperr"
	"github.com/s09z/go-members-blog/internal/delivery/http/middleware"
)

// Service is what the handlers need from the auth use cases.
type Service interface {
	SignUp(ctx context.Context, email, password string) error
	SignIn(ctx context.Context, email, password string) (usecase.Tokens, error)
	SignOut(ctx context.Context, rawSessionToken, rawRefreshToken string) error
	VerifyEmail(ctx context.Context, rawToken string) error
	RequestReset(ctx context.Context, email string) error
	ConfirmReset(ctx context.Context, rawToken, newPassword string) error
}

// Deps are the handler's dependencies.
type Deps struct {
	Service    Service
	Errors     *httperr.Renderer
	Logger     *slog.Logger
	Limiter    middleware.Limiter
	Clock      Clock
	TrustProxy bool
	// ProviderSignIn shows the provider links on the sign-in and sign-up
	// pages. Set it only where the provider routes are mounted.
	ProviderSignIn bool
}

// Handler serves the sign-up, verify, sign-in, sign-out and reset pages.
type Handler struct {
	Deps
	floor, resetFloor time.Duration
}

// New returns a Handler.
func New(d Deps) *Handler {
	return &Handler{Deps: d, floor: MinResponseTime, resetFloor: ResetResponseTime}
}

// Register mounts the auth routes. Every POST is wrapped as
// LimitFormBody → RateLimit → handler, so an oversize body or an exhausted
// limit is answered before any credential check or password hashing.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /signup", h.signUpForm)
	mux.Handle("POST /signup", h.limited(h.signUp, delivery.SignUpRule(h.TrustProxy)))
	mux.HandleFunc("GET /verify", h.verifyForm)
	mux.Handle("POST /verify", h.limited(h.verify, delivery.VerifyConfirmRule(h.TrustProxy)))
	mux.HandleFunc("GET /signin", h.signInForm)
	mux.Handle("POST /signin", h.limited(h.signIn,
		delivery.SignInIPRule(h.TrustProxy), delivery.SignInEmailRule(h.TrustProxy)))
	mux.HandleFunc("POST /signout", h.signOut)
	mux.HandleFunc("GET /reset", h.resetForm)
	mux.Handle("POST /reset", h.limited(h.resetRequest, delivery.ResetRequestRule(h.TrustProxy)))
	mux.HandleFunc("GET /reset/confirm", h.resetConfirmForm)
	mux.Handle("POST /reset/confirm", h.limited(h.resetConfirm, delivery.ResetConfirmRule(h.TrustProxy)))
}

func (h *Handler) limited(fn http.HandlerFunc, rules ...middleware.Rule) http.Handler {
	var next http.Handler = fn
	for i := len(rules) - 1; i >= 0; i-- {
		next = middleware.RateLimit(h.Limiter, rules[i])(next)
	}
	return delivery.LimitFormBody(next)
}

func (h *Handler) signUpForm(w http.ResponseWriter, r *http.Request) {
	h.render(w, r, http.StatusOK, authviews.SignUp(authviews.FormData{}, delivery.ViewerFrom(r.Context()), h.ProviderSignIn))
}

func (h *Handler) signUp(w http.ResponseWriter, r *http.Request) {
	start := h.Clock.Now()
	c := readCredentials(r)
	if f, ok := c.check(); !ok {
		h.render(w, r, http.StatusUnprocessableEntity, authviews.SignUp(f, delivery.ViewerFrom(r.Context()), h.ProviderSignIn))
		return
	}
	err := h.Service.SignUp(r.Context(), c.email, c.password)
	if f, ok := signUpProblem(c, err); err != nil && ok {
		h.render(w, r, http.StatusUnprocessableEntity, authviews.SignUp(f, delivery.ViewerFrom(r.Context()), h.ProviderSignIn))
		return
	}
	if err != nil {
		h.Errors.Render(w, r, err)
		return
	}
	// New and duplicate addresses get this same page after the same delay.
	pad(r.Context(), h.Clock, start, h.floor)
	h.render(w, r, http.StatusOK, authviews.Message("Check your email",
		"If the address can be used, we sent a message with the next steps. The link works once.",
		"", "", delivery.ViewerFrom(r.Context())))
}

// verifyForm only shows the confirm button: a GET must not use the token.
func (h *Handler) verifyForm(w http.ResponseWriter, r *http.Request) {
	f := authviews.FormData{Token: r.URL.Query().Get("token")}
	h.render(w, r, http.StatusOK, authviews.VerifyConfirm(f, delivery.ViewerFrom(r.Context())))
}

func (h *Handler) verify(w http.ResponseWriter, r *http.Request) {
	if err := h.Service.VerifyEmail(r.Context(), r.PostFormValue("token")); err != nil {
		h.Errors.Render(w, r, err)
		return
	}
	h.render(w, r, http.StatusOK, authviews.Message("Email verified",
		"Thanks. Your email address is confirmed.", "/signin", "Sign in", delivery.ViewerFrom(r.Context())))
}

func (h *Handler) signInForm(w http.ResponseWriter, r *http.Request) {
	h.render(w, r, http.StatusOK, authviews.SignIn(authviews.FormData{}, delivery.ViewerFrom(r.Context()), h.ProviderSignIn))
}

func (h *Handler) signIn(w http.ResponseWriter, r *http.Request) {
	c := readCredentials(r)
	if f, ok := c.check(); !ok {
		h.render(w, r, http.StatusUnprocessableEntity, authviews.SignIn(f, delivery.ViewerFrom(r.Context()), h.ProviderSignIn))
		return
	}
	tokens, err := h.Service.SignIn(r.Context(), c.email, c.password)
	if errors.Is(err, authdomain.ErrInvalidCredentials) {
		// One message for an unknown email and a wrong password.
		f := authviews.FormData{Email: c.email, FormError: msgBadCredentials}
		h.render(w, r, http.StatusUnauthorized, authviews.SignIn(f, delivery.ViewerFrom(r.Context()), h.ProviderSignIn))
		return
	}
	if err != nil {
		h.Errors.Render(w, r, err)
		return
	}
	if err := signOutCookies(r, h.Service); err != nil { // the sign-in this one replaces
		h.Errors.Render(w, r, err)
		return
	}
	middleware.SetAuthCookies(w, tokens)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// signOut revokes what the request's cookies name. If the session middleware
// renewed during this request, those are the older tokens; they lead to the
// same family, so the new ones are revoked too, and the clearing cookies below
// follow the middleware's, which makes them the ones the browser keeps.
func (h *Handler) signOut(w http.ResponseWriter, r *http.Request) {
	if err := signOutCookies(r, h.Service); err != nil {
		h.Errors.Render(w, r, err)
		return
	}
	middleware.ClearAuthCookies(w)
	http.Redirect(w, r, "/signin", http.StatusSeeOther)
}

// signOutCookies revokes the sign-in named by the request's cookies. A request
// with neither cookie revokes nothing.
func signOutCookies(r *http.Request, s SignOuter) error {
	// A missing cookie is the same as an empty value.
	var session, refresh string
	if c, err := r.Cookie(middleware.SessionCookie); err == nil {
		session = c.Value
	}
	if c, err := r.Cookie(middleware.RefreshCookie); err == nil {
		refresh = c.Value
	}
	if session == "" && refresh == "" {
		return nil
	}
	return s.SignOut(r.Context(), session, refresh)
}

func (h *Handler) resetForm(w http.ResponseWriter, r *http.Request) {
	h.render(w, r, http.StatusOK, authviews.ResetRequest(authviews.FormData{}, delivery.ViewerFrom(r.Context())))
}

func (h *Handler) resetRequest(w http.ResponseWriter, r *http.Request) {
	start := h.Clock.Now()
	email := readCredentials(r).email
	if email == "" {
		f := authviews.FormData{EmailError: msgEmailRequired}
		h.render(w, r, http.StatusUnprocessableEntity, authviews.ResetRequest(f, delivery.ViewerFrom(r.Context())))
		return
	}
	// The per-account limit is checked here, not in the middleware: an
	// exhausted one sends nothing but gets the usual answer, never a 429.
	rule := delivery.ResetEmailRule(h.TrustProxy)
	allowed, err := h.Limiter.Allow(r.Context(), rule.Name+":"+rule.KeyFunc(r), rule.Limit, rule.Window)
	if err != nil { // fail closed, like middleware.RateLimit
		h.Logger.ErrorContext(r.Context(), "rate limit", "rule", rule.Name, "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if allowed {
		if err := h.Service.RequestReset(r.Context(), email); err != nil {
			// Only known addresses reach the mailer, so surfacing this error
			// would reveal which addresses exist. Log it and answer as usual.
			// Only the type: a mail server's reply can quote the address.
			h.Logger.ErrorContext(r.Context(), "request password reset", "error_type", fmt.Sprintf("%T", err))
		}
	}
	pad(r.Context(), h.Clock, start, h.resetFloor)
	h.render(w, r, http.StatusOK, authviews.Message("Check your email",
		"If that address belongs to an account, we sent a link to reset the password. It works once and expires in 30 minutes.",
		"", "", delivery.ViewerFrom(r.Context())))
}

func (h *Handler) resetConfirmForm(w http.ResponseWriter, r *http.Request) {
	f := authviews.FormData{Token: r.URL.Query().Get("token")}
	h.render(w, r, http.StatusOK, authviews.ResetConfirm(f, delivery.ViewerFrom(r.Context())))
}

func (h *Handler) resetConfirm(w http.ResponseWriter, r *http.Request) {
	token, password := r.PostFormValue("token"), r.PostFormValue("password")
	f := authviews.FormData{Token: token}
	if password == "" {
		f.PasswordError = msgPasswordRequired
		h.render(w, r, http.StatusUnprocessableEntity, authviews.ResetConfirm(f, delivery.ViewerFrom(r.Context())))
		return
	}
	err := h.Service.ConfirmReset(r.Context(), token, password)
	if msg, ok := passwordProblem(err); err != nil && ok {
		f.PasswordError = msg
		h.render(w, r, http.StatusUnprocessableEntity, authviews.ResetConfirm(f, delivery.ViewerFrom(r.Context())))
		return
	}
	if err != nil {
		h.Errors.Render(w, r, err) // an invalid or used token maps to 400 in the composition root
		return
	}
	h.render(w, r, http.StatusOK, authviews.Message("Password updated",
		"Your password was changed and every other session was signed out.", "/signin", "Sign in",
		delivery.ViewerFrom(r.Context())))
}

// render writes the component to a buffer first so a template error becomes a
// clean 500 page instead of a half-written response.
func (h *Handler) render(w http.ResponseWriter, r *http.Request, status int, c templ.Component) {
	var buf bytes.Buffer
	if err := c.Render(r.Context(), &buf); err != nil {
		h.Errors.Render(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}
