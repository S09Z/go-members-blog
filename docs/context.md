# Project context

Read this first in every session. Update **Status** when a plan task finishes.

## What this is

A personal blog about subscription fatigue and people rebuilding paid apps
(budget trackers, baby-tracking tools) themselves. The blog is a vehicle: the
owner's real goal is to **learn, by writing them by hand**:

1. a member subscription system (sign-up, one paid tier, payment status via
   webhooks, content gating), and
2. social sign-in with OAuth (GitHub and Google), alongside email + password.

Success = the owner can explain and debug every step of both flows because
they wrote them, and the blog works end to end locally and on Vercel.

## Owner

Comfortable with Go. Wants concise plans; explanations should focus on OAuth,
sessions and Stripe. Conversation language: Thai (code, commits, docs in
English).

## Decisions (approved 2026-12-01)

| Area | Decision |
|---|---|
| Language / web | Go ≥ 1.25, stdlib `net/http`, templ, htmx. No framework |
| Data | PostgreSQL 17, pgx, sqlc, goose. Neon in production |
| CSS | Tailwind v4 standalone CLI (generated CSS committed). Visual design is **frozen**: plain, minimal pages until a design is chosen |
| Architecture | Clean Architecture per feature: domain → usecase → repository / delivery; shared adapters in `infrastructure`; depguard enforces layers |
| Sign-in | Hand-written GitHub and Google OAuth (state + PKCE, no oauth2 lib) + email/password (argon2id, verify email, reset). Sessions: 15-min session token renewed by a rotating refresh token (30 days, reuse detection). Link accounts on shared **verified** email. Passkeys = phase 2 |
| Subscription | Free + one monthly Paid plan, Stripe **test mode**. Access granted only by verified webhooks |
| Content | Markdown posts, `access: public | members | paid`, embedded with `go:embed`. Gated pages show the excerpt only |
| Newsletter | Members only, opt-in from account page, PDPA consent recorded, sent by a GitHub Actions job |
| Proxy / deploy | Caddy locally (`https://blog.localhost`); Vercel in production (Go preset), Resend for mail; migrations via GitHub Actions before deploy; GitHub and Google sign-in disabled on Preview |
| Standards | OWASP Top 10:2025, ASVS 5.0 (L2 auth/session/OAuth, L1 access/input), RFC 9700, NIST 800-63B, PDPA, PCI via Stripe Checkout only |
| Process | GitHub Flow, CI, Dependabot, Conventional Commits, ADRs |

## Status

- [x] Design spec approved
- [x] Roadmap (7 plans) and Plan 1 (Foundation) written
- [x] Plan 1 — Foundation: Tasks 1–6 built and tested locally; Task 7 files written
      (CI, deploy workflow, ADRs, ASVS tracker) but **not yet run on GitHub/Vercel**
      (needs the owner steps below)
- [x] Plan 2 — Email + password auth: built and reviewed on branch
      `feat/email-password-auth` (commits ad71f08..7d9a93c)
      Verification: integration flow test passes with `TEST_DATABASE_URL`; `make lint`
      0 issues; `make check-generated` passes; `make vuln` **FAILS** on 31 Go
      standard-library vulnerabilities fixed in go1.26.9–1.26.11 (project pins go1.26.0;
      toolchain bump is an owner decision). **Not yet merged to main or deployed**; the
      owner to-do list below is still open.
- [ ] Plan 3 — GitHub and Google OAuth: Tasks 1–9 built (GitHub and Google
      sign-in create a session; their routes are not mounted when
      `APP_ENV=preview`; sessions last 15 minutes and the session middleware
      renews them with a rotating refresh token, migration 00004; both
      callbacks share a limit of 10 per 15 minutes per IP; end-to-end tests
      run against fake providers and ASVS rows are in
      `docs/security/asvs.md`). Not tried against real Google. Owner decision
      pending: whether Google linking should trust `email_verified` for any
      email domain
- [ ] Plans 4–7: not yet written (written one at a time, after the previous ships)

Recommended execution: **Native** for Plan 1; **subagent-driven** for the
auth and billing plans (2–4).

## Open items / owner to-dos

- Repository: `S09Z/go-members-blog` (module `github.com/s09z/go-members-blog`).
  It was empty when cloned; Plan 1's branch `feat/foundation` still has to be
  pushed (needs push access). **This container is ephemeral — push before the
  session ends.**
- Vercel project (Framework Preset: Go — confirm against Vercel's current Go
  docs, which could not be fetched here), Neon (prod + preview branches),
  Resend account + verified domain, two GitHub OAuth Apps (local, production),
  two Google OAuth clients (local, production; callback
  `BASE_URL` + `/auth/google/callback`), Stripe test account with one monthly
  Price, Stripe CLI.
- GitHub repository secrets for CI/deploy: `VERCEL_TOKEN`, `VERCEL_ORG_ID`,
  `VERCEL_PROJECT_ID`, `PROD_DATABASE_URL`, `PREVIEW_DATABASE_URL`; Vercel env
  vars per environment: `APP_ENV`, `BASE_URL`, `DATABASE_URL`,
  `TRUST_PROXY_HEADERS=true`, `MAIL_DRIVER`, `MAIL_FROM`, `RESEND_API_KEY`
  (production uses `MAIL_DRIVER=resend`). Locally, `APP_ENV=development` needs
  `MAIL_DRIVER=smtp` and `SMTP_ADDR` (Mailpit).
- OAuth credentials: `GITHUB_CLIENT_ID`, `GITHUB_CLIENT_SECRET`,
  `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET` are required at startup unless
  `APP_ENV=preview`. **Set them in Vercel (production) before Plan 3 reaches
  `main`**, or the deployed app will not start. Locally, add them to `.env`
  (git-ignored); `docker compose` passes them to the app.
- Branch protection on `main`: require `generate`, `test`, `lint`, `vuln`,
  `secrets`.
- First run on a Docker host: `docker compose up` (Caddy, app, Postgres) was
  not verifiable in the authoring container.
- Owner decisions from Plan 2 review:
  - Resolved by Plan 3 Task 8: cookie lifetime. Nothing slides. The session and
    its cookie both last 15 minutes, and the session middleware sets new cookies
    when it renews them with the refresh token.
  - Decided 2026-12-01: `GET /verify` only shows a confirm page; `POST /verify`
    uses the token. Still possible: someone who presses the button for an account
    they did not create activates it with its creator's password.
  - Go toolchain: bump go.mod to a go1.26.x that fixes the stdlib
    vulnerabilities (affects CI and Vercel).
  - SMTP mail driver is accepted when `APP_ENV=production`; decide whether to
    reject it.
  - Deferred minors are listed in
    `.superpowers/sdd/2026-12-01-02-email-password-auth/progress.md` (not
    committed; keep as reference only).

## Domain glossary

- **Member** — a signed-in person; has a **Tier** (`free` | `paid`).
- **Access** — a post's visibility: `public`, `members`, `paid`.
- **Opt-in** — a member's consent to receive the newsletter.
- **Ports** — interfaces declared in `usecase`, implemented by adapters.

## Reference

- Spec: `docs/superpowers/specs/2026-12-01-member-blog-design.md`
- Plans: `docs/superpowers/plans/`
- Rules for agents: `.claude/rules/` (Karpathy guidelines, architecture, security)
