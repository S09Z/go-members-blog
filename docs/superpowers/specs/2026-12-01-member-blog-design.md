# Member Blog — Design

Date: 2026-12-01
Status: approved by owner section by section on 2026-12-01 (see Decision log)

## Intent

A personal blog about subscription fatigue and people rebuilding paid apps
(budget trackers, baby-tracking tools) themselves. The blog is the vehicle;
the real goal is **learning**: understand, by writing it by hand, how

1. a **member subscription system** works — sign-up, a paid tier, how payment
   status reaches the app, and gating content by tier;
2. **social sign-in with OAuth** works — redirect, `state`, callback,
   code-for-token exchange, fetching the user, creating a session.

Success = the owner can explain and debug every step of both flows because
they wrote each step, and the blog actually works end to end locally.

## Goals

- Sign in with GitHub or Google (OAuth 2.0 authorization-code flow, written by hand).
- Sign up / sign in with email + password, with email verification and
  password reset.
- One account per person: GitHub and email/password link to the same member
  when they share a verified email.
- Membership tiers: **Free** (signed-in member) and **Paid** (one monthly plan
  via Stripe, test mode).
- Posts can be public, members-only, or paid-only; the server enforces it.
- Members can manage/cancel their paid plan (Stripe Customer Portal).
- Newsletter for **members only**: a signed-in member with a verified email
  opts in from their account; the owner can send a post to opted-in members;
  every email has a one-click unsubscribe.
- **Phase 2:** Passkeys (WebAuthn) as an additional sign-in method, after
  GitHub OAuth and email/password are complete.

## Non-goals

- Visual design. The design is frozen; pages use plain, minimal HTML/CSS
  until a design is chosen later. Templates should be easy to restyle.
- Multiple paid tiers, annual plans, coupons, trials, taxes.
- An admin web UI for writing posts (posts are Markdown files, see below).
- Scaling beyond a personal blog (multi-region, queues, high-volume email).
- Other OAuth providers — GitHub and Google only.

## Anti-goals (a failure even if it "works")

- Auth or OAuth hidden inside a library that does the flow for you
  (no Auth.js-style packages, no `goth`, no hosted auth like Clerk/Auth0).
  `golang.org/x/oauth2` is also avoided so the token exchange is visible.
- Trusting the browser for payment status. Paid access is granted only from
  verified Stripe webhooks, never from the Checkout success redirect.
- Real money or real inboxes during development.

## Constraints

- Language: **Go** (owner's choice).
- Code lives in a **GitHub** repository; deploys to **Vercel** (owner's
  choice). Runs locally with Docker Compose.
- Vercel runs the Go server as functions: instances are short-lived and
  can run in parallel, the filesystem is read-only, and there are no
  background workers. Nothing may rely on in-process memory being shared or
  kept between requests.
- Secrets (GitHub client secret, Stripe keys) come from environment
  variables / `.env`, never committed.

## Approaches considered

| Approach | Trade-off | Outcome |
|---|---|---|
| Next.js full-stack, hand-written auth | Familiar real-world stack; framework behavior blurs request flow | Rejected — owner is bored of Next.js |
| Hono + htmx on Bun | Explicit routes, still TypeScript | Not chosen |
| SvelteKit | Pleasant UI building; framework rules on top of OAuth | Not chosen |
| **Go stdlib `net/http` + templ + htmx** | Most explicit — every header, cookie, redirect visible; learning Go alongside | **Chosen by owner** |
| Auth library (Better Auth, Auth.js, goth) | Fastest; hides exactly what's being learned | Dropped |

## Decided stack

- **Go 1.23+**, standard library `net/http` with method/path routing patterns
  (`mux.HandleFunc("GET /auth/github", ...)`). No web framework.
- **templ** for HTML templates, **htmx** for small interactions
  (newsletter form, etc.). Server-rendered, single origin.
- **PostgreSQL** via **pgx**; queries with **sqlc**; migrations with **goose**.
- Passwords: **argon2id** (`golang.org/x/crypto/argon2`).
- Payments: **Stripe** test mode, `stripe-go` SDK for API calls, Checkout +
  webhooks + Customer Portal. Stripe CLI forwards webhooks locally.
- Email: plain SMTP (`net/smtp`) to **Mailpit** locally.
- Posts: **Markdown files** with front matter (`title`, `date`, `slug`,
  `access: public|members|paid`), rendered with **goldmark** (raw HTML stays
  escaped — never `WithUnsafe()`).
- Forms: **gorilla/schema** decodes form values into structs;
  **go-playground/validator** validates them.
- CSS: **Tailwind CSS** via the standalone CLI (no Node). The generated
  `app.css` is committed and embedded; CI fails if it is out of date (same
  rule as templ and sqlc output), so Vercel needs no extra build step.
- Config: **caarlos0/env** reads env vars into a struct. Logging: `log/slog`.
- Dev tooling: **air** (live reload), `templ generate --watch`,
  **golangci-lint** (with gosec), **govulncheck**, **gitleaks**.
- No web framework (Gin/Echo/Fiber) — Go 1.22+ routing is enough.

### Reverse proxy
- **Production:** Vercel's edge is the reverse proxy (HTTPS, compression,
  static files, `X-Forwarded-For`). The app trusts Vercel's forwarded
  client-IP header only when running on Vercel.
- **Local:** **Caddy** sits in front of the Go app in Docker Compose so
  development behaves like production.
  - Terminates HTTPS. Locally Caddy's internal CA serves
    `https://blog.localhost`, so `Secure` cookies and HSTS behave like
    production (replaces mkcert).
  - Compression and caching for static assets (served by the Go app from
    `internal/web/static` via `go:embed`).
  - Sets `X-Forwarded-For` / `X-Forwarded-Proto`; strips any client-sent
    copies.
- The Go app listens only on the internal network (not published to the
  host) and trusts `X-Forwarded-*` **only** from the proxy. Rate limiting
  keys on the real client IP from that header.
- Security headers are set in the **Go middleware** (so they are part of
  what's learned and tested); Caddy adds only HSTS.
- OAuth callback and Stripe URLs use the public `https://blog.localhost`
  base URL from config, never the internal address.
- `/webhooks/stripe` must reach Go with the raw, unmodified body (no proxy
  body rewriting) so signature checks pass.
- Considered: Nginx (more config, manual certs), Traefik (label-based,
  more moving parts). Caddy chosen for automatic HTTPS and a short config.

### Security libraries and practices
- Random tokens: `crypto/rand`; token comparison:
  `crypto/subtle.ConstantTimeCompare`; token storage: SHA-256 hash.
- Passwords: argon2id (`golang.org/x/crypto/argon2`, or the
  `alexedwards/argon2id` wrapper).
- **Breached-password check:** at sign-up and password reset, query the
  Have I Been Pwned range API with the first 5 hex chars of the SHA-1 hash
  (k-anonymity) and reject matches. If the API is unreachable, allow the
  password and log a warning (fail open). Implemented as a port with an
  adapter so tests use a fake.
- CSRF: `http.CrossOriginProtection` from the standard library if the Go
  version in use has it (verify when planning); otherwise `filippo.io/csrf`.
  Avoid `gorilla/csrf`.
- Rate limiting on sign-in, sign-up, password reset and verification-email
  resend, stored in **Postgres** (fixed-window counters) because Vercel
  instances don't share memory. `golang.org/x/time/rate` is not enough on
  its own here.
- Security headers middleware (hand-written): CSP with per-request nonce
  (`templ.WithNonce`), `frame-ancestors 'none'`, `X-Content-Type-Options:
  nosniff`, `Referrer-Policy: strict-origin-when-cross-origin`.
- Stripe: always `webhook.ConstructEvent` before acting on an event.
- `bluemonday` only if user-generated HTML is ever added (not now).
- Practices: identical error messages for unknown email vs wrong password
  and for password-reset requests; rotate session on sign-in; drop other
  sessions on password reset; minimal GitHub scopes; never log passwords,
  tokens or secrets.

## How it works

### Sessions
- Random 32-byte session token in an `HttpOnly`, `Secure`, `SameSite=Lax`
  cookie named `__Host-session` (HTTPS works locally through Caddy, so `Secure` is always on). The DB stores only a SHA-256 hash of the token.
- Session middleware loads the member on each request into the request
  context. The session token expires after **15 minutes** of life. It is
  renewed with a refresh token, not by sliding.
- **Refresh token:** random 32-byte token in an `HttpOnly`, `Secure`,
  `SameSite=Lax` cookie named `__Host-refresh` with `Path=/`. The DB stores its
  SHA-256 hash with an expiry and a `family_id` (one per sign-in).
- **Total lifetime:** a sign-in lasts at most 30 days. Only a sign-in sets that
  end; a refresh token issued by a renewal inherits the expiry of the token it
  replaces, and no session outlives it. The cookie's `Max-Age` is still counted
  from when it was set, so a browser may keep a cookie the server no longer
  accepts. Expired rows are not cleaned up yet.
- **Renewal:** there is no refresh endpoint. When a request has no live session
  but carries a refresh token, the session middleware renews it and serves the
  request as that member. Static assets and the health check never renew.
- **Caching:** every response that goes through the session middleware carries
  `Cache-Control: no-store`; static assets and the health check do not.
- **Rotation:** each renewal issues a new session token and a new refresh token,
  marks the old refresh token used and records the new one as its successor
  (atomically, so only one request wins).
- **Grace period:** a used refresh token presented again within 10 seconds of
  its latest rotation is treated as a parallel request: it gets a new session
  token only.
- **Lost response:** after those 10 seconds, if the used token has not expired
  and its successor is still there, never presented, the browser is taken to
  have missed the answer. The successor is marked superseded, a new session and
  refresh token are issued and recorded as the successor, and the 10 seconds
  start again. This is logged at info level.
- **Reuse detection:** the whole family is revoked, and the request continues
  signed out, when a superseded token is presented (at any time), or a used
  token is presented after the 10 seconds and cannot be recovered: its successor
  was used, superseded, missing or never recorded, or the token has expired. A
  warning is logged. Both log lines carry the member and family ids only.
- **Accepted risks.** The server cannot tell a lost response from a thief:
  - Someone holding a used token whose successor the real browser has but has
    not yet presented (the browser is idle) can recover it. The thief then keeps
    access, rotating their own tokens, until the real browser comes back with
    the superseded token, or until the 30-day end if it never does.
  - If instead the thief rotates a token first and the browser then recovers it,
    the theft shows only if the thief presents the superseded token. Sessions
    already issued to the thief last until their own expiry, at most 15 minutes.
  - Within the 10 seconds after a rotation or recovery, **each** replay of the
    old token yields another 15-minute session, not just one.
- Session ID rotates on sign-in, and a successful sign-in (password or
  provider) revokes the sign-in the browser already had. Sign-out finds the
  family from the refresh token (used or not) and deletes its session and
  refresh rows. Password reset deletes all of the member's sessions and refresh
  tokens.
- CSRF: `SameSite=Lax` plus cross-origin request protection on every
  non-GET request (see Security libraries).

### Google and GitHub OAuth (hand-written)
Both providers use the same hand-written authorization-code flow with `state`
and PKCE; the provider adapters differ only in URLs, scopes and profile fields.

**Google:** scope `openid email`; authorize at
`accounts.google.com/o/oauth2/v2/auth`, token at `oauth2.googleapis.com/token`,
profile from the ID token's `sub`, `email` and `email_verified` claims. Only
`email_verified = true` may link or create an account. The Google flow also
sends a `nonce` and checks it in the ID token.

**GitHub:**
1. `GET /auth/github` — generate random `state` (and PKCE verifier), store in a
   short-lived cookie, redirect to `github.com/login/oauth/authorize` with
   `scope=read:user user:email`.
2. `GET /auth/github/callback` — compare `state`, POST to
   `github.com/login/oauth/access_token` with the code, get access token.
3. Call `api.github.com/user` and `api.github.com/user/emails`; take the
   primary **verified** email.
4. Find member by `(provider='github', provider_user_id)`; else by verified
   email (link); else create. Create session, redirect home.

### Email + password
- Sign-up stores argon2id hash, sends a verification link (single-use,
  hashed, expiring token). The link opens a confirm page; only its button
  (`POST /verify`) uses the token, so mail scanners that fetch links do not
  verify anyone. Unverified members can sign in but are not linked to OAuth
  accounts and cannot buy a plan until verified.
- Password reset: same token mechanism, invalidates other sessions.
- Basic sign-in rate limiting: 10 per 15 minutes per IP plus 100 per hour per
  account.

### Subscription (Stripe)
1. `POST /billing/checkout` (signed-in, verified) — create/reuse Stripe
   Customer, create Checkout Session for the one monthly Price, redirect.
2. Success page says "processing" — it does **not** grant access.
3. `POST /webhooks/stripe` — verify signature, handle
   `checkout.session.completed`, `customer.subscription.updated`,
   `customer.subscription.deleted`. Upsert the `subscriptions` row
   (status, current period end). Handle events idempotently (store event IDs).
4. Tier = Paid when subscription status is `active` or `trialing`
   (`past_due` keeps access until period end); otherwise Free.
5. `POST /billing/portal` — redirect to Stripe Customer Portal for cancel /
   card changes.

### Account page
- `GET /account` (signed in): email + verification status, linked GitHub
  account, current tier and renewal date, Upgrade / Manage billing button,
  newsletter opt-in toggle, sign out. *(Builder's call.)*

### Content gating
- `GET /posts/{slug}`: public → full post; members → full post if signed in;
  paid → full post if Paid. Otherwise show the excerpt plus a sign-in or
  upgrade prompt. Gating is server-side only.

### Newsletter (members only)
- `POST /account/newsletter` (htmx toggle on the account page) — a signed-in
  member with a **verified email** opts in or out. Opt-in records consent
  time and source (PDPA). No anonymous email signup, so no separate
  double opt-in is needed: the email was already verified at sign-up.
- Sending: a CLI command (`go run ./cmd/newsletter send <slug>`), run from a
  GitHub Actions `workflow_dispatch` job, emails a post to opted-in
  members (paid posts send only the excerpt + link to Free members).
- Each email has an unsubscribe link with a signed, single-purpose token
  (works without signing in) plus `List-Unsubscribe` and
  `List-Unsubscribe-Post` headers.

## Source control and deployment

### GitHub
- One repository; `main` is always deployable. GitHub Flow: a branch per
  feature, pull request into `main`.
- **GitHub Actions CI** on every PR: `templ generate` + `sqlc generate`
  check (no diff), `go test ./...` against a Postgres service container,
  golangci-lint (with gosec), govulncheck, gitleaks.
- Branch protection on `main`: CI must pass. Dependabot for Go modules and
  Actions. Conventional Commits.
- Decisions recorded as short ADRs in `docs/adr/`.

### Vercel
- Vercel's GitHub integration: every PR gets a **Preview** deployment;
  merging to `main` deploys **Production**.
- Go server preset: entrypoint `cmd/server/main.go`, listens on `PORT`.
  Go version comes from `go.mod`. (Vercel has labelled its Go runtime
  Beta — confirm the current status when planning.)
- Posts (`content/posts`), templates' static assets and migrations are
  bundled into the binary with `go:embed`; nothing is read from or
  written to the filesystem at runtime.

| Concern | Local | Vercel |
|---|---|---|
| HTTPS / proxy | Caddy | Vercel edge |
| Database | Postgres in Docker | **Neon** Postgres via the Vercel Marketplace (pooled connection string) |
| Email | Mailpit | **Resend** (needs a sending domain with SPF, DKIM, DMARC) |
| Stripe | test mode + Stripe CLI | test mode on Preview; test mode on Production until the owner switches to live |
| GitHub OAuth | OAuth App for `blog.localhost` | separate OAuth App for the production domain |
| Google OAuth | OAuth client for `blog.localhost` | separate OAuth client for the production domain |
| Secrets | `.env` (git-ignored) | Vercel environment variables, split Preview / Production |

- **Migrations:** run with goose from a GitHub Actions job on merge to
  `main`, before Vercel promotes the deployment — never at app startup.
- **Newsletter sending:** a GitHub Actions `workflow_dispatch` job runs
  `cmd/newsletter send <slug>` against production (no long-running work
  inside a Vercel function).
- **Expired sessions/tokens cleanup:** a Vercel Cron Job calls a protected
  endpoint once a day.
- **Preview deployments and OAuth sign-in:** preview URLs change per PR
  and a callback URL must be registered exactly (a GitHub OAuth App allows
  only one), so GitHub and Google sign-in are disabled on Previews
  (email/password still works there). *(Builder's call.)*
- **Stripe webhooks:** one endpoint per environment registered in the
  Stripe dashboard, each with its own signing secret.

## Standards and practices

- **OWASP Top 10:2025** as a checklist, mapped to this app: access control
  (content gating, account pages), security misconfiguration (headers,
  proxy, cookies), software supply chain (govulncheck, Dependabot,
  pinned Actions), authentication failures (OAuth, passwords, sessions),
  logging and alerting (auth and billing events logged without secrets).
- **OWASP ASVS 5.0 Level 2** for the authentication, session management
  and OAuth chapters; **Level 1** for access control and input validation.
  Each chosen requirement is listed in `docs/security/asvs.md` with its
  status and the test that covers it (or why it is not applicable).
- **OWASP Cheat Sheets:** Authentication, Session Management, Password
  Storage, OAuth 2.0, CSRF, Forgot Password.
- **RFC 9700 (OAuth 2.0 Security BCP):** PKCE, `state`, exact redirect URI.
- **NIST SP 800-63B** for password rules: minimum length, no composition
  rules, no forced rotation, block known-breached passwords (Have I Been
  Pwned range API).
- **PDPA (Thailand):** newsletter consent recorded, privacy policy page,
  members can delete their account and data.
- **PCI DSS:** card data never touches the app (Stripe Checkout only).
- **AI-assisted coding:** human review of every auth and payment change;
  verify that suggested packages exist and are the intended ones.
- OWASP LLM / Agentic Top 10 (2026) apply only if AI features are added
  later.

## Data model (initial)

- `members` (id, email, email_verified_at, password_hash nullable, name,
  avatar_url, stripe_customer_id, created_at)
- `oauth_accounts` (member_id, provider, provider_user_id, unique(provider,
  provider_user_id))
- `sessions` (token_hash, member_id, expires_at, created_at)
- `email_tokens` (token_hash, member_id, purpose: verify|reset, expires_at,
  used_at)
- `subscriptions` (member_id, stripe_subscription_id, status, price_id,
  current_period_end, updated_at)
- `stripe_events` (event_id, processed_at)
- `rate_limits` (key, window_start, count)
- `newsletter_optins` (member_id PK, opted_in_at, opted_out_at nullable,
  source)

## Architecture

**Style: Clean Architecture, layered per feature** (owner's choice over the
lighter "hexagonal-lite" option). Each feature has the same four layers;
shared adapters live in `infrastructure`.

### Layers and the dependency rule

```
delivery/http ─┐
repository ────┼──▶ usecase ──▶ domain
infrastructure ┘
```

Dependencies point inward only. Inner layers never import outer ones.

| Layer | Contains | May import |
|---|---|---|
| `domain` | Entities and value objects (`Member`, `Tier`, `Session`, `Subscription`, `Post`, `Access`), domain errors, pure rules (`Member.IsPaid`, `Post.CanBeReadBy`) | standard library only |
| `usecase` | Application services, one per use case group (`SignInWithOAuth`, `StartCheckout`, `ApplyBillingEvent`), and the **ports** (interfaces) they need: `MemberRepository`, `SessionRepository`, `OAuthProvider`, `PaymentGateway`, `Mailer`, `BreachChecker`, `Clock`, `TxManager` | its own `domain`, other features' `domain` |
| `repository` | Postgres implementations of the repository ports, using sqlc-generated code | `usecase`, `domain`, `internal/infrastructure/db` |
| `delivery/http` | Handlers, request forms + validation, templ views for the feature, mapping domain errors → HTTP status | `usecase`, `domain`, `internal/delivery/http` shared parts |
| `infrastructure` (shared) | External-service adapters implementing ports: GitHub OAuth, Stripe, Resend/SMTP mail, HIBP, rate limiter, config, clock, DB pool + sqlc | ports from `usecase` packages |

Rules:
- `domain` has no tags for JSON/DB, no `context`, no I/O.
- Use cases receive dependencies via constructor (`usecase.NewAuth(members,
  sessions, github, mailer, breach, clock)`), never globals.
- Cross-feature calls go through another feature's **usecase interface**, not
  its repository (e.g. billing asks `member` use cases to set the tier).
- Transactions are opened by use cases through a `TxManager` port, not by
  handlers or repositories.
- `cmd/server/main.go` is the composition root: config → infrastructure →
  repositories → use cases → handlers → router.

### File structure

```
member-blog/
├── cmd/
│   ├── server/main.go                 # composition root; Vercel entrypoint
│   └── newsletter/main.go             # "send <slug>" CLI (same wiring, no HTTP)
├── internal/
│   ├── member/
│   │   ├── domain/                    # member.go, tier.go, errors.go
│   │   ├── usecase/                   # service.go, ports.go
│   │   ├── repository/postgres/       # member_repo.go
│   │   └── delivery/http/             # account_handler.go, views/account.templ
│   ├── auth/
│   │   ├── domain/                    # session.go, credential.go, token.go, oauth_identity.go, errors.go
│   │   ├── usecase/                   # signup.go, signin.go, oauth.go, verify_email.go,
│   │   │                              # reset_password.go, sessions.go, ports.go
│   │   ├── repository/postgres/       # session_repo.go, credential_repo.go, token_repo.go, identity_repo.go
│   │   └── delivery/http/             # handlers, forms/, views/ (signin, signup, reset)
│   ├── billing/
│   │   ├── domain/                    # subscription.go, status.go (status → tier rule), errors.go
│   │   ├── usecase/                   # checkout.go, portal.go, apply_event.go, ports.go
│   │   ├── repository/postgres/       # subscription_repo.go, event_repo.go
│   │   └── delivery/http/             # checkout_handler.go, webhook_handler.go, views/
│   ├── post/
│   │   ├── domain/                    # post.go, access.go
│   │   ├── usecase/                   # read_post.go, list_posts.go, ports.go
│   │   ├── repository/embedfs/        # markdown loader from go:embed
│   │   └── delivery/http/             # post_handler.go, views/
│   ├── newsletter/
│   │   ├── domain/                    # optin.go, issue.go
│   │   ├── usecase/                   # optin.go, send_issue.go, unsubscribe.go, ports.go
│   │   ├── repository/postgres/       # optin_repo.go
│   │   └── delivery/http/             # optin_handler.go, unsubscribe_handler.go
│   ├── infrastructure/
│   │   ├── config/                    # env → struct
│   │   ├── db/                        # pgx pool, TxManager, sqlc/ (generated, do not edit)
│   │   ├── github/                    # OAuthProvider (hand-written HTTP)
│   │   ├── stripe/                    # PaymentGateway via stripe-go
│   │   ├── mail/                      # resend.go, smtp.go
│   │   ├── hibp/                      # BreachChecker
│   │   ├── ratelimit/                 # Postgres-backed limiter
│   │   └── clock/
│   └── delivery/http/                 # shared HTTP layer
│       ├── router.go                  # mounts each feature's handlers
│       ├── middleware/                # session, security headers, CSRF, rate limit, request ID, logging, recover
│       ├── httperr/                   # one place: domain error → status + page
│       ├── views/                     # layout.templ, components/
│       └── static/                    # input.css (Tailwind config lives here), app.css (generated), htmx.min.js
├── db/
│   ├── migrations/                    # goose SQL (go:embed)
│   └── queries/                       # sqlc SQL, one file per feature
├── content/posts/                     # *.md (go:embed)
├── docs/
│   ├── adr/                           # 0001-go-stdlib.md, 0002-clean-architecture.md, ...
│   ├── security/asvs.md               # ASVS requirement → status → test
│   └── superpowers/specs/             # this document
├── test/
│   ├── fakes/                         # fake GitHub OAuth server, Stripe event fixtures, fake HIBP
│   └── integration/                   # end-to-end flows against Postgres
├── .github/workflows/                 # ci.yml, migrate.yml, newsletter.yml
├── Caddyfile                          # local only
├── docker-compose.yml                 # caddy, app, postgres, mailpit (local only)
├── vercel.json                        # preset, cron
├── sqlc.yaml
├── .golangci.yml                      # includes depguard rules enforcing the layer imports
├── .air.toml
├── .env.example
├── Makefile                           # dev, generate (templ, sqlc, css), migrate, lint, test
└── go.mod
```

The layer rule is **enforced by `depguard`** in golangci-lint (e.g. any
`*/domain` package importing anything outside the standard library fails
CI), so the architecture can't drift silently.

### Clean code conventions

- Follow **Effective Go** and **Go Code Review Comments**; `gofmt` /
  `goimports` enforced by golangci-lint.
- Package names say what they provide; never `utils`, `helpers` or `common`.
- Errors: return, don't panic; wrap with context
  (`fmt.Errorf("start checkout: %w", err)`); domain errors as sentinels or
  typed errors in `domain`, mapped to HTTP status only in `httperr`.
- `context.Context` is the first parameter of every use case and port
  method that does I/O.
- Ports are small (1–3 methods) and declared in the `usecase` layer that
  consumes them.
- Domain rules are pure functions or methods so they are trivially
  unit-tested.
- Table-driven tests; `_test.go` next to the code; hand-written fakes over
  generated mocks.
- Comments explain *why*; every exported identifier has a doc comment.
- Structured logs with `slog`, request ID on every line, never secrets.

## Testing

- Unit tests for token hashing, password hashing, access rules, OAuth state
  validation, webhook event handling (fixture payloads).
- Handler tests with `httptest` and the fake GitHub server in `test/fakes`
  (configurable base URL) so the OAuth flow is tested without the real
  GitHub.
- Use cases tested with in-memory fakes of their ports; repositories and
  infrastructure adapters tested against real Postgres / fake servers.
- Integration tests in `test/integration` run full flows (sign up → verify
  → sign in; GitHub OAuth; checkout → webhook → paid access).
- Postgres-backed tests against the Compose database.

## Owner setup needed

- Create a GitHub OAuth App (callback
  `https://blog.localhost/auth/github/callback`).
- Create a Google OAuth client (callback
  `https://blog.localhost/auth/google/callback`).
- Stripe account in test mode: one Product with one monthly Price; Stripe CLI
  for `stripe listen --forward-to https://blog.localhost/webhooks/stripe`
  (with `--skip-verify` for Caddy's local certificate).
- Trust Caddy's local root certificate once so the browser accepts
  `https://blog.localhost`.
- Create the GitHub repository and connect it to a Vercel project.
- Add Neon (Vercel Marketplace) and a Resend account with a verified
  sending domain; a second GitHub OAuth App for the production domain.

## Left to the builder

- Exact package boundaries and function names within the layout above.
- Rate-limit numbers, session length, token expiry times.
- Price and currency live in Stripe; the app only reads `STRIPE_PRICE_ID`
  from env. *(Builder's call.)*
- Excerpt = optional `excerpt` front matter, else the first paragraph.
  *(Builder's call.)*
- Minimal CSS for unstyled pages.
- Logging approach (`log/slog` suggested).

## Decision log (owner approvals, 2026-12-01)

| Topic | Decision |
|---|---|
| Core stack | Approved: Go stdlib + templ + htmx, Postgres + pgx + sqlc + goose |
| Sign-in | Approved, **plus Passkeys as phase 2** |
| Subscription | Approved: Free + one monthly Paid plan, Stripe test mode |
| Newsletter | Changed: **members only** (opt-in from account) |
| Helper libraries | Changed: **Tailwind now** (standalone CLI) instead of Pico CSS |
| Security | Approved, **plus HIBP breached-password check** |
| Proxy and deployment | Approved: Caddy locally; Vercel + Neon + Resend; Actions for migrations and newsletter |
| Standards and process | Changed: **ASVS Level 2** for auth, session and OAuth chapters |
| Architecture | Changed: **full Clean Architecture** (domain / usecase / repository / delivery per feature) |
| Owner's Go level | Comfortable — plan stays concise, explanations focus on OAuth, sessions and Stripe |

