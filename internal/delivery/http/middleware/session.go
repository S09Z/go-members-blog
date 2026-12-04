package middleware

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	authusecase "github.com/s09z/go-members-blog/internal/auth/usecase"
	member "github.com/s09z/go-members-blog/internal/member/domain"
)

// Authenticator resolves a raw session token to its member, and renews a
// sign-in from its refresh token.
type Authenticator interface {
	Authenticate(ctx context.Context, rawSessionToken string) (member.Member, error)
	Refresh(ctx context.Context, rawRefreshToken string) (authusecase.Renewal, error)
}

type memberKey struct{}

// MemberFrom returns the member loaded by Session, or nil when anonymous.
func MemberFrom(ctx context.Context) *member.Member {
	m, _ := ctx.Value(memberKey{}).(*member.Member)
	return m
}

// Session loads the signed-in member into the request context. Without a live
// session it renews one from the refresh cookie and sets the new cookies. A
// request with neither is anonymous, and cookies that no longer work are
// cleared. Any other failure is a 500 that leaves the cookies alone: treating a
// database outage as "signed out" would silently drop them. Cookie values are
// never logged.
func Session(a Authenticator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, err := signedIn(w, r, a)
			if err != nil {
				slog.ErrorContext(r.Context(), "authenticate session", "err", err)
				http.Error(w, "internal server error", http.StatusInternalServerError)
				return
			}
			if m != nil {
				r = r.WithContext(context.WithValue(r.Context(), memberKey{}, m))
			}
			next.ServeHTTP(w, r)
		})
	}
}

// signedIn returns the request's member, or nil for an anonymous one, and
// brings the sign-in cookies up to date.
func signedIn(w http.ResponseWriter, r *http.Request, a Authenticator) (*member.Member, error) {
	session := cookieValue(r, SessionCookie)
	if session != "" {
		m, err := a.Authenticate(r.Context(), session)
		if err == nil {
			return &m, nil
		}
		if !errors.Is(err, authdomain.ErrSessionNotFound) {
			return nil, err
		}
	}
	refresh := cookieValue(r, RefreshCookie)
	if refresh == "" {
		if session != "" {
			clearCookie(w, SessionCookie)
		}
		return nil, nil
	}
	renewal, err := a.Refresh(r.Context(), refresh)
	if errors.Is(err, authdomain.ErrSessionNotFound) {
		ClearAuthCookies(w)
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	SetAuthCookies(w, renewal.Tokens)
	return &renewal.Member, nil
}

// cookieValue returns the named cookie's value, or "" without one.
func cookieValue(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return c.Value
}
