// Package delivery holds the HTTP pieces shared by every feature: router,
// middleware, error rendering, layout and static assets.
package delivery

import (
	"net"
	"net/http"
	"strings"
)

// ClientIP returns the caller's IP address. Behind a trusted proxy it is the
// first X-Forwarded-For entry (the proxy overwrites client-sent values);
// otherwise, or when the header is empty, it is the TCP peer address.
func ClientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		first, _, _ := strings.Cut(r.Header.Get("X-Forwarded-For"), ",")
		if ip := strings.TrimSpace(first); ip != "" {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
