package delivery

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"time"

	"github.com/s09z/go-members-blog/internal/delivery/http/middleware"
	member "github.com/s09z/go-members-blog/internal/member/domain"
)

const maxFormBytes = 64 << 10

// LimitFormBody caps request bodies at 64 KiB (413 when the declared length is larger). Mount it outside the rate-limit
// middleware so the limiter never reads an unbounded form.
func LimitFormBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength > maxFormBytes {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
		next.ServeHTTP(w, r)
	})
}

func ipRule(name string, limit int, window time.Duration, trustProxy bool) middleware.Rule {
	return middleware.Rule{
		Name: name, Limit: limit, Window: window,
		KeyFunc: func(r *http.Request) string { return ClientIP(r, trustProxy) },
	}
}

// SignInIPRule limits sign-in attempts to 10 per 15 minutes per client IP.
func SignInIPRule(trustProxy bool) middleware.Rule {
	return ipRule("signin-ip", 10, 15*time.Minute, trustProxy)
}

// SignUpRule limits sign-ups to 5 per hour per client IP.
func SignUpRule(trustProxy bool) middleware.Rule {
	return ipRule("signup-ip", 5, time.Hour, trustProxy)
}

// ResetRequestRule limits password-reset requests to 5 per hour per client IP.
func ResetRequestRule(trustProxy bool) middleware.Rule {
	return ipRule("reset-ip", 5, time.Hour, trustProxy)
}

// ResetConfirmRule limits password-reset confirmations to 10 per hour per
// client IP; each attempt costs an argon2 hash.
func ResetConfirmRule(trustProxy bool) middleware.Rule {
	return ipRule("reset-confirm-ip", 10, time.Hour, trustProxy)
}

// VerifyConfirmRule limits email confirmations to 10 per hour per client IP.
func VerifyConfirmRule(trustProxy bool) middleware.Rule {
	return ipRule("verify-confirm-ip", 10, time.Hour, trustProxy)
}

// VerifyResendRule limits verification resends to 3 per hour per client IP.
func VerifyResendRule(trustProxy bool) middleware.Rule {
	return ipRule("resend-ip", 3, time.Hour, trustProxy)
}

// GitHubCallbackRule limits OAuth callbacks to 10 per 15 minutes per client IP.
// Despite its name it covers every provider's callback, and they share one
// bucket; each allowed callback may call the provider.
func GitHubCallbackRule(trustProxy bool) middleware.Rule {
	return ipRule("oauth-callback-ip", 10, 15*time.Minute, trustProxy)
}

// SignInEmailRule limits sign-in attempts to 100 per hour per account, keyed
// by emailKey. It is far above SignInIPRule, and mounted after it, so that one
// client cannot keep an account locked out. trustProxy is unused but keeps the
// constructors alike.
func SignInEmailRule(_ bool) middleware.Rule {
	return middleware.Rule{Name: "signin-email", Limit: 100, Window: time.Hour, KeyFunc: emailKey}
}

// ResetEmailRule limits password-reset requests to 3 per hour per account,
// keyed by emailKey. It is not mounted as middleware: the reset handler checks
// it itself, so that an exhausted limit looks like any other request.
// trustProxy is unused but keeps the constructors alike.
func ResetEmailRule(_ bool) middleware.Rule {
	return middleware.Rule{Name: "reset-email", Limit: 3, Window: time.Hour, KeyFunc: emailKey}
}

// emailKey is the SHA-256 of the form's normalized email, so the raw address
// never reaches the limiter table. An email that fails normalization is keyed
// on the hash of the raw value.
func emailKey(r *http.Request) string {
	raw := r.PostFormValue("email") // parsed form is cached for the handler
	if e, err := member.NormalizeEmail(raw); err == nil {
		raw = e
	}
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
