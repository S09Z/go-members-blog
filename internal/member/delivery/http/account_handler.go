// Package memberhttp is the HTTP delivery layer of the member feature.
package memberhttp

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	delivery "github.com/s09z/go-members-blog/internal/delivery/http"
	"github.com/s09z/go-members-blog/internal/delivery/http/httperr"
	"github.com/s09z/go-members-blog/internal/delivery/http/middleware"
	memberviews "github.com/s09z/go-members-blog/internal/member/delivery/http/views"
)

const resentNotice = "If your address still needs verifying, we sent a new verification link."

// Service is what the account handlers need from the auth use cases.
type Service interface {
	ResendVerification(ctx context.Context, memberID uuid.UUID) error
}

// Deps are the handler's dependencies.
type Deps struct {
	Service    Service
	Errors     *httperr.Renderer
	Logger     *slog.Logger
	Limiter    middleware.Limiter
	TrustProxy bool
}

// Handler serves the account page.
type Handler struct{ Deps }

// New returns a Handler.
func New(d Deps) *Handler { return &Handler{Deps: d} }

// Register mounts the account routes. The resend POST is wrapped as
// LimitFormBody → RateLimit → handler.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /account", h.account)
	resend := delivery.LimitFormBody(
		middleware.RateLimit(h.Limiter, delivery.VerifyResendRule(h.TrustProxy))(http.HandlerFunc(h.resend)))
	mux.Handle("POST /account/resend-verification", resend)
}

func (h *Handler) account(w http.ResponseWriter, r *http.Request) {
	m := delivery.ViewerFrom(r.Context())
	if m == nil {
		http.Redirect(w, r, "/signin", http.StatusSeeOther)
		return
	}
	notice := ""
	if r.URL.Query().Get("resent") == "1" {
		notice = resentNotice
	}
	var buf bytes.Buffer
	if err := memberviews.Account(m, notice).Render(r.Context(), &buf); err != nil {
		h.Errors.Render(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}

// resend acts only on the signed-in member from the session, never on the
// request. Whatever happens, the member is sent back with the same message.
func (h *Handler) resend(w http.ResponseWriter, r *http.Request) {
	m := delivery.ViewerFrom(r.Context())
	if m == nil {
		http.Redirect(w, r, "/signin", http.StatusSeeOther)
		return
	}
	id, err := uuid.Parse(m.ID)
	if err == nil {
		err = h.Service.ResendVerification(r.Context(), id)
	}
	if err != nil {
		// Only the type: a mail server's reply can quote the address.
		h.Logger.ErrorContext(r.Context(), "resend verification", "member_id", m.ID, "error_type", fmt.Sprintf("%T", err))
	}
	http.Redirect(w, r, "/account?resent=1", http.StatusSeeOther)
}
