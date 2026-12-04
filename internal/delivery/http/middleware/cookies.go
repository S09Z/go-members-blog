package middleware

import (
	"net/http"
	"time"

	authusecase "github.com/s09z/go-members-blog/internal/auth/usecase"
)

// The sign-in cookies. The middleware and the handlers set and clear them only
// through this file, so their attributes cannot drift apart. The __Host- prefix
// makes a browser refuse the cookie unless it is Secure, has Path=/ and has no
// Domain, so no other host or path can plant one.
const (
	SessionCookie = "__Host-session"
	RefreshCookie = "__Host-refresh"
)

// SetAuthCookies sets the session cookie, and the refresh cookie when there is
// a new refresh token: without one the browser keeps the cookie it has.
func SetAuthCookies(w http.ResponseWriter, t authusecase.Tokens) {
	setCookie(w, SessionCookie, t.Session, int(authusecase.SessionTTL/time.Second))
	if t.Refresh != "" {
		setCookie(w, RefreshCookie, t.Refresh, int(authusecase.RefreshTTL/time.Second))
	}
}

// ClearAuthCookies removes both sign-in cookies from the browser.
func ClearAuthCookies(w http.ResponseWriter) {
	clearCookie(w, SessionCookie)
	clearCookie(w, RefreshCookie)
}

func clearCookie(w http.ResponseWriter, name string) { setCookie(w, name, "", -1) }

// setCookie writes a sign-in cookie; maxAge -1 clears it.
func setCookie(w http.ResponseWriter, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	})
}
