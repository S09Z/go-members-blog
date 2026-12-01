package middleware

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	member "github.com/s09z/go-members-blog/internal/member/domain"
)

// Authenticator resolves a raw session token to its member.
type Authenticator interface {
	Authenticate(ctx context.Context, rawSessionToken string) (member.Member, error)
}

type memberKey struct{}

// MemberFrom returns the member loaded by Session, or nil when anonymous.
func MemberFrom(ctx context.Context) *member.Member {
	m, _ := ctx.Value(memberKey{}).(*member.Member)
	return m
}

// Session loads the signed-in member into the request context. A missing
// cookie means anonymous. An unknown or expired session clears the cookie and
// continues as anonymous. Any other failure is a 500: treating a database
// outage as "signed out" would silently drop the visitor's session cookie.
// The cookie value is never logged.
func Session(a Authenticator, cookieName string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := r.Cookie(cookieName)
			if err != nil || c.Value == "" {
				next.ServeHTTP(w, r)
				return
			}
			m, err := a.Authenticate(r.Context(), c.Value)
			switch {
			case err == nil:
				r = r.WithContext(context.WithValue(r.Context(), memberKey{}, &m))
			case errors.Is(err, authdomain.ErrSessionNotFound):
				http.SetCookie(w, &http.Cookie{
					Name: cookieName, Value: "", Path: "/", MaxAge: -1,
					HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
				})
			default:
				slog.ErrorContext(r.Context(), "authenticate session", "err", err)
				http.Error(w, "internal server error", http.StatusInternalServerError)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
