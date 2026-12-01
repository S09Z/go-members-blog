package middleware

import "net/http"

// CrossOrigin rejects cross-site state-changing requests (CSRF) using the
// standard library's Sec-Fetch-Site / Origin checks.
func CrossOrigin(next http.Handler) http.Handler {
	return http.NewCrossOriginProtection().Handler(next)
}
