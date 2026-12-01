# ASVS tracker

Target: OWASP ASVS 5.0 — **Level 2** for Authentication, Session Management and
OAuth; **Level 1** for Authorization (access control) and input validation.
Chapter names are listed as the author recalls them for ASVS 5.0; verify
numbering against the official document before citing requirement IDs. Each
requirement actually addressed gets its own row below with a status and the
test that covers it (or why it is not applicable).

Status: `todo` · `partial` · `done` · `n/a`

| Chapter | Level | Plan | Status | Evidence / notes |
|---|---|---|---|---|
| Encoding and sanitization (output encoding, XSS) | L1 | 1 | partial | templ escapes by default; goldmark without `WithUnsafe` (`TestLoad_EscapesRawHTML`). `templ.Raw` only on renderer output |
| Validation and business logic | L1 | 2–5 | todo | forms + `go-playground/validator` arrive with auth |
| Web frontend security (CSP, headers, CSRF) | L1 | 1 | partial | `TestSecurityHeaders_*`, `TestCrossOrigin_*`; HSTS from Caddy/Vercel (unverified here) |
| Authentication | L2 | 2 | todo | argon2id, HIBP, verify email, reset, rate limits |
| Session management | L2 | 2 | todo | hashed tokens, rotation, revocation, cookie flags |
| Authorization (access control) | L1 | 1, 4 | partial | `Post.CanBeReadBy`, `TestPostPage_*` gating; paid tier from webhooks in Plan 4 |
| Self-contained tokens | — | — | n/a | no JWTs; opaque session tokens |
| OAuth and OIDC | L2 | 3 | todo | state + PKCE, exact redirect URI, verified email linking |
| Cryptography | L1 | 2 | todo | `crypto/rand`, SHA-256 token hashes, constant-time compare |
| Secure communication | L1 | 1 | partial | HTTPS at Caddy/Vercel; `Secure` cookies from Plan 2 |
| Configuration | L1 | 1 | partial | env-only secrets, `.env` git-ignored, gitleaks in CI, govulncheck |
| Data protection (PDPA) | L1 | 5 | todo | consent record, delete account, privacy page |
| Secure coding and architecture | L1 | 1 | partial | depguard layer rules, golangci-lint with gosec |
| Logging and error handling | L1 | 1 | partial | no query strings in logs (`TestLogger_OmitsQueryString`), no stack/internal text in pages (`TestRecover_HidesStack`, `TestRender_UnknownErrorIs500WithoutDetails`) |
