package middleware_test

import (
	"net/http/httptest"
	"testing"

	"github.com/s09z/go-members-blog/internal/auth/usecase"
	"github.com/s09z/go-members-blog/internal/delivery/http/middleware"
)

// The names on the wire. With the __Host- prefix a browser accepts a cookie
// only when it is Secure, has Path=/ and has no Domain, so a clearing cookie
// needs the same attributes as the one that set it.
func TestAuthCookies_HostPrefixedNames(t *testing.T) {
	set := httptest.NewRecorder()
	middleware.SetAuthCookies(set, usecase.Tokens{Session: "s", Refresh: "r"})
	wantCookies(t, set, cookies{
		"__Host-session": {"s", sessionMaxAge},
		"__Host-refresh": {"r", refreshMaxAge},
	})

	cleared := httptest.NewRecorder()
	middleware.ClearAuthCookies(cleared)
	wantCookies(t, cleared, cookies{"__Host-session": {"", -1}, "__Host-refresh": {"", -1}})
}
