# Security rules

Targets: OWASP Top 10:2025 as checklist; ASVS 5.0 **L2** for authentication,
session and OAuth, **L1** for access control and input validation; RFC 9700
(OAuth BCP); NIST SP 800-63B (passwords); PDPA.

## Never

- Use an auth/OAuth library that performs the flow for you (no Auth.js-style
  packages, `goth`, `golang.org/x/oauth2`, Clerk, Auth0). The flows are
  hand-written on purpose — that is the point of the project.
- Grant paid access from the Stripe Checkout success redirect. Only a
  **signature-verified webhook** (`webhook.ConstructEvent`) may change a tier.
- Store raw session, verification or reset tokens — store SHA-256 hashes.
- Use `math/rand` for anything security-related; use `crypto/rand`.
- Compare secrets with `==`; use `crypto/subtle.ConstantTimeCompare`.
- Log passwords, tokens, cookies, `Authorization`, Stripe or GitHub secrets.
- Enable goldmark `WithUnsafe()` or use `templ.Raw` on untrusted content.
- Commit `.env` or any key. `.env.example` holds names only.
- Take card data — Stripe Checkout only.

## Always

- Hash passwords with argon2id; reject breached passwords (HIBP range API,
  k-anonymity) at sign-up and reset; follow NIST 800-63B (length, no forced
  composition or rotation).
- Cookies: `HttpOnly`, `Secure`, `SameSite=Lax`; rotate the session ID on
  sign-in; revoke other sessions on password reset.
- OAuth: random `state` + PKCE verifier bound to the browser session; exact
  redirect URI; minimal scopes (`read:user user:email`); link accounts only on
  a **verified** email.
- Same response and timing for "unknown email" and "wrong password", and for
  password-reset requests.
- Content gating is enforced on the server; gated pages render only the
  excerpt.
- Webhooks are idempotent (store event IDs) and read the raw body.
- Rate-limit sign-in, sign-up, reset and verification resend (Postgres-backed).
- Trust `X-Forwarded-For` only when `TRUST_PROXY_HEADERS=true`.
- Each ASVS requirement addressed gets a row and a test reference in
  `docs/security/asvs.md`.

## AI-assisted coding

- A human reviews every change to auth, sessions, OAuth, billing and
  webhooks.
- Verify that any suggested package exists and is the intended one before
  adding it; pin versions.
- Never paste secrets into prompts or commit messages.
