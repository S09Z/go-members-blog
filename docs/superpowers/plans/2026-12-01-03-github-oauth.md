# GitHub and Google OAuth, with Refresh Tokens — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Members can sign in with GitHub or Google using a hand-written authorization-code flow with `state` and PKCE; a verified provider email links to an existing account or creates a new one; and sessions renew through a rotating refresh token.

**Architecture:** A `GitHub` infrastructure adapter does the HTTP calls to GitHub (authorize URL, token exchange, user and emails). The `auth` usecase owns the flow decisions (state check, account linking, session creation) and depends only on ports. The adapter is tested against a fake GitHub server in `test/fakes`. GitHub sign-in is disabled on Preview deployments.

**Tech Stack:** Go 1.26, stdlib `net/http`, `crypto/rand`, `crypto/sha256`, pgx, sqlc, goose, the Plan 2 session and rate-limit code.

**Spec:** `docs/superpowers/specs/2026-12-01-member-blog-design.md` (sections "GitHub OAuth (hand-written)", "Reverse proxy", "Preview deployments and GitHub sign-in", "Standards and practices").

**Depends on:** Plan 2 (email + password auth), on `development` as of merge `1fe1e9c`.

## Global Constraints

- No OAuth library (no `golang.org/x/oauth2`, goth, Auth.js). The flow is hand-written.
- `state` and the PKCE verifier are random from `crypto/rand`; the state cookie is `HttpOnly; Secure; SameSite=Lax`, short-lived (10 minutes).
- Compare `state` with `crypto/subtle.ConstantTimeCompare`.
- Scopes exactly `read:user user:email`.
- Redirect URI is exact: `BASE_URL + "/auth/github/callback"`, built from config, never from the request host.
- Only the primary **verified** email from `api.github.com/user/emails` may link or create an account.
- GitHub sign-in is disabled when `APP_ENV=preview` (routes return 404).
- Never log the access token, the code, the client secret or the state value.
- Google: scope `openid email`; only `email_verified = true` links or creates an account.
- Both providers: link by email only to a member whose own email is verified (`email_verified_at` set). Spec: unverified members are not linked to OAuth accounts.
- Refresh token: 32-byte `crypto/rand` value, SHA-256 hash stored with `family_id`, 30-day expiry, cookie `refresh` (later renamed `__Host-refresh`) (`HttpOnly; Secure; SameSite=Lax; Path=/`). The session middleware renews with it (no refresh endpoint). Each use rotates it; reuse within 10 seconds of first use issues a session only; later reuse revokes the family.
- Session token lifetime is 15 minutes (replaces the Plan 2 30-day sliding session; Task 8 changes Plan 2 code).

## Review Focus

1. **Missing or mismatched state** — callback with no state cookie, a different state, or a reused state must fail before any token exchange. Test: `TestCallback_RejectsStateMismatch` (Task 4).
2. **Replayed callback** — the same code or state used twice must fail on the second use. Test: `TestCallback_StateIsSingleUse` (Task 4).
3. **Unverified or missing primary email** — a GitHub account whose primary email is unverified must not link to, or create, a member by email. Test: `TestLink_IgnoresUnverifiedEmail` (Task 5).
4. **Existing email, different provider** — a verified GitHub email matching an existing email/password member whose email is verified links to that member, and no second member is created. Test: `TestLink_VerifiedEmailLinksExistingMember` (Task 5).
5. **GitHub user renames or changes email** — the same GitHub account (same provider user id) must still find its member after its email changes. Test: `TestLink_FindsByProviderUserIDFirst` (Task 5).
6. **Refresh token reuse** — a refresh token used again after the 10-second grace period must revoke its whole family; the request continues signed out. Parallel requests inside the grace period stay signed in. Tests: `TestRefresh_ReuseRevokesFamily`, `TestRefresh_ParallelUseWithinGrace` (Task 8).
7. **Google unverified email** — a Google account with `email_verified = false` must not link or create. Test: `TestGoogleLink_IgnoresUnverifiedEmail` (Task 7).
8. **Unverified local account with the same email (pre-hijacking)** — someone signs up with another person's email and never verifies it; the real owner then signs in with the provider. The sign-in must be rejected: no link, no new member, no session. Test: `TestLink_RejectsUnverifiedExistingMember` (Task 5).

---

## Phase 1 — Foundation

### Task 1: Plan document and phase split (sub-task `plan3-phase-1-a`)

**Files:**
- Create: `docs/superpowers/plans/2026-12-01-03-github-oauth.md` (this file; phases and sub-tasks are its headings)

**Interfaces:**
- Consumes: none.
- Produces: this plan, which later sub-tasks follow.

- [ ] **Step 1: Commit the plan**

```bash
git add docs/superpowers/plans/2026-12-01-03-github-oauth.md
git commit -m "docs: plan 3 github oauth"
```

Verification: `git log -1 --stat` lists this file only.

### Task 2: Config and OAuth primitives

**Files:**
- Modify: `internal/infrastructure/config/config.go` (add `GitHubClientID`, `GitHubClientSecret`; required only when `APP_ENV` is not `preview`)
- Create: `internal/infrastructure/github/pkce.go` (state and PKCE verifier generation, S256 challenge)
- Test: `internal/infrastructure/github/pkce_test.go`

**Interfaces:**
- Produces: `github.NewState() (state string, err error)`, `github.NewVerifier() (string, error)`, `github.Challenge(verifier string) string` (base64url of SHA-256, no padding).

- [ ] **Step 1: Write the failing test** — `TestChallenge_MatchesRFC7636Example` using the RFC 7636 appendix B vector; `TestNewState_IsRandom` (two calls differ, length ≥ 32 bytes encoded).
- [ ] **Step 2: Run it to see it fail** — `go test ./internal/infrastructure/github -run TestChallenge -v` → undefined symbols.
- [ ] **Step 3: Implement** the three functions in `pkce.go`.
- [ ] **Step 4: Run it to see it pass.**
- [ ] **Step 5: Commit** `feat(auth): github config and pkce primitives`.

### Task 3: oauth_accounts table

**Files:**
- Create: `db/migrations/00003_oauth_accounts.sql`
- Create: `db/queries/oauth.sql`
- Test: `internal/infrastructure/db/migrations_test.go` (extend)

**Interfaces:**
- Produces (sqlc): `CreateOAuthAccount`, `GetOAuthAccount(provider, providerUserID)`, `GetMemberIDByOAuthAccount`.
- Schema: `oauth_accounts(member_id uuid references members on delete cascade, provider text not null, provider_user_id text not null, primary key (provider, provider_user_id))`.

- [ ] **Step 1: Failing test** — `TestMigrations_OAuthAccountsExist`.
- [ ] **Step 2: Run, see it fail.**
- [ ] **Step 3: Add migration and queries; run `make generate`; commit generated code.**
- [ ] **Step 4: Run, see it pass; `make check-generated` clean for this change.**
- [ ] **Step 5: Commit** `feat(auth): oauth_accounts table`.

---

## Phase 2 — Flow

### Task 4: Start and callback handlers (state and code exchange)

**Files:**
- Create: `internal/infrastructure/github/client.go` (`AuthorizeURL(state, challenge) string`, `ExchangeCode(ctx, code, verifier) (token string, err error)`; base URLs configurable for tests)
- Create: `internal/auth/usecase/github.go` (`StartGitHub() (redirectURL, stateCookieValue)`, `FinishGitHub(ctx, state, cookieState, code, verifier)`)
- Create: `internal/auth/delivery/http/github_handler.go`
- Create: `test/fakes/github/server.go` (fake GitHub: `/login/oauth/access_token`, `/user`, `/user/emails`)
- Test: `internal/auth/delivery/http/github_handler_test.go`

**Interfaces:**
- Produces routes: `GET /auth/github` (302 to GitHub, sets state cookie), `GET /auth/github/callback`.
- Ports declared in usecase: `GitHubProvider` with `Exchange(ctx, code, verifier) (accessToken string, err error)` and `Profile(ctx, accessToken) (GitHubProfile, error)`.

- [ ] **Step 1: Failing tests** — `TestCallback_RejectsStateMismatch`, `TestCallback_StateIsSingleUse`, `TestStart_SetsHardenedStateCookie`.
- [ ] **Step 2: Run, see them fail.**
- [ ] **Step 3: Implement** handlers, usecase and fake server. The state cookie is cleared after one callback, whatever the outcome.
- [ ] **Step 4: Run, see them pass.**
- [ ] **Step 5: Commit** `feat(auth): github start and callback with state check`.

### Task 5: Account linking on verified email

**Files:**
- Create: `internal/auth/usecase/link.go` (`LinkGitHub(ctx, profile) (member.Member, error)`)
- Test: `internal/auth/usecase/link_test.go`

**Interfaces:**
- Consumes: `GitHubProfile{ProviderUserID string; PrimaryVerifiedEmail string; PrimaryVerified bool}`.
- Rules: look up by `(github, provider_user_id)` first; else, for a verified provider email, look up the member with that email:
  - member's `email_verified_at` is set → link (insert `oauth_accounts`);
  - member's `email_verified_at` is null → return `authdomain.ErrOAuthEmailUnverified` and write nothing (the provider proves who owns the mailbox, not who set that account's password);
  - no member → create a verified member with no password and insert `oauth_accounts`.
  An unverified provider email never links or creates.
- The error page for `ErrOAuthEmailUnverified` tells the person to verify that account's email first (Task 6 maps the error; Task 7 reuses the same rules).

- [ ] **Step 1: Failing tests** — the `TestLink_*` cases in Review Focus items 3–5 and 8, plus `TestLink_CreatesNewMemberWhenNoMatch`.
- [ ] **Step 2: Run, see them fail.**
- [ ] **Step 3: Implement** `LinkGitHub` with the lookup order above, inside a transaction.
- [ ] **Step 4: Run, see them pass.**
- [ ] **Step 5: Commit** `feat(auth): link github accounts on verified email`.

### Task 6: Session on sign-in and Preview gate

**Files:**
- Modify: `internal/auth/delivery/http/github_handler.go` (on success create a session, rotate the session id, redirect to `/`)
- Modify: `internal/delivery/http/router.go` or `cmd/server/main.go` (mount the GitHub routes only when `APP_ENV != preview`)
- Test: `internal/auth/delivery/http/github_handler_test.go`

**Interfaces:**
- Consumes: Plan 2 `Service` session creation (or add `CreateSessionFor(ctx, memberID) (rawToken, error)` to the Plan 2 service).

- [ ] **Step 1: Failing tests** — `TestCallback_SetsSessionCookie`, `TestGitHub_NotFoundOnPreview`.
- [ ] **Step 2: Run, see them fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run, see them pass.**
- [ ] **Step 5: Commit** `feat(auth): github sign-in creates session; disabled on preview`.

---

### Task 7: Google sign-in

**Files:**
- Create: `internal/infrastructure/google/client.go` (`AuthorizeURL`, `ExchangeCode`, ID-token claims parsing; ID token signature verified with Google's JWKS, not only decoded)
- Modify: `internal/auth/delivery/http/github_handler.go` → generic `provider_handler.go` taking a provider name (`github` | `google`); routes `GET /auth/google`, `GET /auth/google/callback`
- Modify: `test/fakes/github/server.go` → add `test/fakes/google/server.go` (token, JWKS, signed ID token)
- Test: `internal/auth/usecase/link_test.go` (Google cases), `internal/auth/delivery/http/provider_handler_test.go`

**Interfaces:**
- Produces: `ProviderProfile{Provider string; ProviderUserID string; Email string; EmailVerified bool}` used by `LinkOAuth` for both providers.

- [ ] **Step 1: Failing tests** — `TestGoogleLink_IgnoresUnverifiedEmail`, `TestGoogle_RejectsBadIDTokenSignature`, `TestGoogle_StateCheckSameAsGitHub`.
- [ ] **Step 2: Run, see them fail.**
- [ ] **Step 3: Implement** the Google adapter and generalise the handler.
- [ ] **Step 4: Run, see them pass.**
- [ ] **Step 5: Commit** `feat(auth): google sign-in`.

### Task 8: Refresh tokens and 15-minute sessions (changes Plan 2)

**Files:**
- Create: `db/migrations/00004_refresh_tokens.sql` (`refresh_tokens(token_hash bytea pk, family_id uuid, member_id uuid references members on delete cascade, expires_at, used_at null, created_at)`; `sessions` gains `family_id uuid`)
- Create: `db/queries/refresh.sql` (mark used with one `UPDATE … WHERE used_at IS NULL … RETURNING`, so concurrent renewals have one winner)
- Modify: `internal/auth/usecase/sessions.go`, `signin.go` (session lifetime 15 min, remove the sliding extend; sign-in creates a family)
- Create: `internal/auth/usecase/refresh.go` (renewal, 10-second grace period, reuse detection)
- Modify: `internal/auth/usecase/reset_password.go` (password reset also deletes all the member's refresh tokens)
- Modify: `internal/delivery/http/middleware/session.go` (renew when there is no live session; set or clear both cookies)
- Modify: `internal/delivery/http/router.go` (`GET /static/` and `/healthz` never read or rotate tokens, so no `Set-Cookie` on cacheable responses)
- Modify: `internal/auth/delivery/http/handler.go`, `github_handler.go` or `provider_handler.go` (set the `refresh` cookie on every sign-in; sign-out finds the family from the refresh token, used or not, and clears both cookies)
- Test: `internal/auth/usecase/refresh_test.go`, `internal/delivery/http/middleware/session_test.go`, `internal/auth/delivery/http/handler_test.go`

**Interfaces:**
- Produces: `Tokens{Session, Refresh string}`, returned by every sign-in.
- Produces: `Refresh(ctx, rawRefresh string) (Renewal, error)` with `Renewal{Member member.Member; Tokens Tokens}`; `Tokens.Refresh` is empty for a grace-period renewal. An unknown, expired or reused token returns `authdomain.ErrSessionNotFound`.
- Cookies (later renamed `__Host-session` and `__Host-refresh`): `session` Max-Age 15 minutes; `refresh` (`HttpOnly; Secure; SameSite=Lax; Path=/`) Max-Age 30 days. No refresh route.

- [ ] **Step 1: Failing tests** — `TestSession_ExpiresAfter15Minutes`, `TestRefresh_RotatesToken`, `TestRefresh_ReuseRevokesFamily` and `TestRefresh_ParallelUseWithinGrace` (Review Focus 6), `TestSessionMiddleware_RenewsExpiredSession`, `TestStatic_NeverRenews`, `TestSignOut_AfterSessionExpiryRevokesFamily`, `TestResetPassword_RevokesRefreshTokens`.
- [ ] **Step 2: Run, see them fail.**
- [ ] **Step 3: Implement** the migration, usecase, middleware and handler changes. Update the Plan 2 tests that assumed the 30-day sliding session.
- [ ] **Step 4: Run the full suite with `TEST_DATABASE_URL`; `make lint` 0 issues.**
- [ ] **Step 5: Commit** `feat(auth): refresh tokens and 15-minute sessions`.

---

## Phase 3 — Hardening and records

### Task 9: Rate limit, ASVS rows, end-to-end test

**Files:**
- Modify: `internal/delivery/http/authlimits.go` (add `GitHubCallbackRule`; the callback rate limit covers both providers' callbacks, `/auth/github/callback` and `/auth/google/callback`)
- Modify: `docs/security/asvs.md` (OAuth and OIDC rows, each with a test name)
- Test: `test/integration/github_flow_test.go` (full flow against the fake GitHub server)

- [ ] **Step 1: Failing integration test** — `TestGitHubFlow_SignInCreatesAndLinks`.
- [ ] **Step 2: Run, see it fail.**
- [ ] **Step 3: Add the rate limit and fix what the flow exposes.**
- [ ] **Step 4: Run it and the full suite with `TEST_DATABASE_URL` set; `make lint` 0 issues.**
- [ ] **Step 5: Commit** `test(auth): github oauth end-to-end and asvs rows`.

---

## Self-Review Notes

- **Spec coverage:** the flow (steps 1–4 of the spec), PKCE and state, verified-email linking, Preview gate, and the ASVS OAuth rows are each covered by a task.
- **Not in this plan:** billing (Plan 4), newsletter (Plan 5), passkeys (Plan 7).
- **Spec change:** the spec's Sessions and sign-in sections were updated for Google and refresh tokens on this branch, owner-approved in chat. The owner later chose renewal in the session middleware over a `POST /auth/refresh` endpoint.
- **Open decision:** the spec leaves the Preview gate as "builder's call"; this plan uses a 404 on `APP_ENV=preview`.
