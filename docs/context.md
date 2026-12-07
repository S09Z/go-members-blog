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
| CSS | Tailwind v4 standalone CLI (generated CSS committed). Visual design: adopt only the **look** of the owner's mockups, after Plan 4; plain, minimal pages until then (decided 2026-12-01) |
| Architecture | Clean Architecture per feature: domain → usecase → repository / delivery; shared adapters in `infrastructure`; depguard enforces layers |
| Sign-in | Hand-written GitHub and Google OAuth (state + PKCE, no oauth2 lib) + email/password (argon2id, verify email, reset). Sessions: 15-min session token renewed by a rotating refresh token (30 days, reuse detection). Link accounts on shared **verified** email. Passkeys = phase 2 |
| Subscription | Free + one monthly Paid plan, Stripe **test mode**. Access granted only by verified webhooks |
| Content | Markdown posts, `access: public | members | paid`, embedded with `go:embed`. Gated pages show the excerpt only |
| Newsletter | Members only, opt-in from account page, PDPA consent recorded, sent by a GitHub Actions job |
| Proxy / deploy | Caddy locally (`https://blog.localhost`); Vercel in production (Go preset), Resend for mail; migrations via GitHub Actions before deploy; GitHub and Google sign-in disabled on Preview |
| Standards | OWASP Top 10:2025, ASVS 5.0 (L2 auth/session/OAuth, L1 access/input), RFC 9700, NIST 800-63B, PDPA, PCI via Stripe Checkout only |
| Process | Local work happens on `development`: commit and push when a sub-task is done, then release it through a PR from `development` to `main` (decided 2026-12-07, replaces GitHub Flow). CI, Dependabot, Conventional Commits, ADRs |

## Status

- [x] Design spec approved
- [x] Roadmap (7 plans) and Plan 1 (Foundation) written
- [x] Plan 1 — Foundation: Tasks 1–6 built and tested locally; Task 7 files written
      (CI, deploy workflow, ADRs, ASVS tracker). CI runs on GitHub and passes on
      `main`; the Deploy workflow fails (see "Deploy" below)
- [x] Plan 2 — Email + password auth: built and reviewed on branch
      `feat/email-password-auth` (commits ad71f08..7d9a93c)
      Verification: integration flow test passes with `TEST_DATABASE_URL`; `make lint`
      0 issues; `make check-generated` passes; `make vuln` passes since PR #21 moved
      `go.mod` from go1.26.0 to 1.26.11 (re-run on `development` 2026-12-01: no
      vulnerabilities found). Merged to `main` (PRs #14 and #46, 2026-12-05/06);
      **not yet deployed**.
- [ ] Plan 3 — GitHub and Google OAuth: Tasks 1–9 built and merged to `main`
      (PR #46, 2026-12-06). GitHub and Google
      sign-in create a session; their routes are not mounted when
      `APP_ENV=preview`; sessions last 15 minutes and the session middleware
      renews them with a rotating refresh token, migration 00004; both
      callbacks share a limit of 10 per 15 minutes per IP; end-to-end tests
      run against fake providers and ASVS rows are in
      `docs/security/asvs.md`. Follow-up hardening merged: PR #40 (breach
      check errors), PR #41 (sign-in limits, revocation, `no-store`, `__Host-`
      cookies). Merged to `development` 2026-12-07, **not yet in `main`**: PR #42
      (reset hardening), PR #43 (sign-in capped at 30 days, reuse logged,
      migration 00005; strict reuse detection kept) and PR #53 (a Google email
      is trusted only for `@gmail.com` or Workspace accounts). Left before this
      is ticked: `development` into `main`, try real GitHub and Google sign-in,
      deploy
- [ ] Deploy: the Deploy workflow on `main` fails at `goose up (production
      database)`. goose tries a local Unix socket, which means
      `PROD_DATABASE_URL` is empty. `migrate-preview` fails on every open PR
      for the same reason (`PREVIEW_DATABASE_URL`). Needs the owner's secrets
      (see owner to-dos)
- [ ] Plan 4 — Billing: not yet written
- [ ] Plan 5 — Newsletter: spec and plan drafted ahead of Plan 4 (draft PR
      #44; its `secrets` check fails because gitleaks flags the test constant
      `goodNewsletterSecret`), and the migration task is started (draft PR #45).
      **This breaks the roadmap rule that a plan is written only after the
      previous one ships; the owner should confirm or pause it**
- [ ] Plans 6–7: not yet written (written one at a time, after the previous ships)

Recommended execution: **Native** for Plan 1; **subagent-driven** for the
auth and billing plans (2–4).

## Open items / owner to-dos

- Repository: `S09Z/go-members-blog` (module `github.com/s09z/go-members-blog`).
  Plan 1's branch `feat/foundation` is pushed and its commits are in `main`.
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
  - SMTP mail driver is accepted when `APP_ENV=production`; decide whether to
    reject it.
  - Deferred minors are listed in
    `.superpowers/sdd/2026-12-01-02-email-password-auth/progress.md` (not
    committed; keep as reference only).

## Design reference (look only)

The owner's mockups are in `resource/` at the root of the main checkout
(git-ignored, so absent from new worktrees; never commit it). Reviewed and
decided 2026-12-01: **adopt the look only** (colour tokens, typography,
components, layout). Scope and behaviour follow the spec. The restyle starts
after Plan 4 ships; its plan is not written yet.

Contents: `design.md` (tokens, components, pages, tiers), `README.md`,
`index.html`, `gallery.html`, `post.html`, `login.html`, `membership.html`,
`assets/`, and `build/build.py`, which generates the five pages (edit it, not
the HTML). The look is a dark photo blog and gallery: gold accent, top bar plus
sidebar shell.

Where the mockups differ from the spec, the spec wins:

| Topic | Mockups assume | What we build |
|---|---|---|
| Subject | Photo journal and gallery | Unchanged: subscription fatigue, rebuilding paid apps |
| Tiers | Visitor, Reader (free), Member, Patron; monthly and yearly; USD | Free + one monthly Paid plan; no Patron, no yearly |
| Wording | "Member" and "Members only" mean paying | Member = any signed-in person; UI labels must tell `members` (free sign-in) from `paid` |
| Sign-in | Email + password and an emailed sign-in link; no GitHub button | GitHub OAuth (plus Google in the Plan 3 branches) + email + password, with OAuth buttons; no sign-in link |
| Sign-up | Name field; newsletter box pre-ticked | Form takes email + password; newsletter opt-in on the account page with recorded consent |
| Newsletter | Anonymous email form on posts; free accounts get new stories | Members only, verified email, opt-in; no anonymous form |
| New features | Gallery, categories, collections, private galleries, full-resolution downloads, saved items, search, share, about, contact, RSS, early access | None for now; leave out their menu items and controls |
| Post data | Category, hero image, caption, camera, location, author, reading time, related posts | Unchanged: `title`, `slug`, `date`, `access`, optional `excerpt` |
| Gating | Locked content blurred or hidden in CSS, "Preview as" switch in `localStorage` | Server-side only: gated viewers receive the excerpt, never the body |

Pages in the spec or app with no mockup, to be styled from the same tokens and
components: account (billing portal, newsletter toggle, linked accounts),
account deletion, email verification, password reset, Checkout "processing",
unsubscribe, privacy policy, errors, journal index, and the signed-in header.

For the restyle plan: the mockup code depends on things the app does not allow
or have.

- Tailwind Play CDN with a v3 `tailwind.config` (and `npx` in the README). The
  app uses the v4 standalone CLI, no Node; tokens would move to CSS `@theme`.
- Google Fonts (Inter, Montserrat, Unbounded). The CSP blocks them: self-host
  with `go:embed` or change the CSP (still undecided).
- Inline `style` attributes: blocked by `style-src 'self'`.
- No image files; CSS gradients stand in for every photo.
- Forms have no `action`; `assets/app.js` only fakes behaviour in the browser
  (preview mode, filters, billing toggle, auth tabs).
- `design.md` and `README.md` suggest Ghost or Next.js + Supabase. That
  contradicts the stack and the hand-written auth goal.

## Domain glossary

- **Member** — a signed-in person; has a **Tier** (`free` | `paid`).
- **Access** — a post's visibility: `public`, `members`, `paid`.
- **Opt-in** — a member's consent to receive the newsletter.
- **Ports** — interfaces declared in `usecase`, implemented by adapters.

## Reference

- Spec: `docs/superpowers/specs/2026-12-01-member-blog-design.md`
- Plans: `docs/superpowers/plans/`
- Rules for agents: `.claude/rules/` (Karpathy guidelines, architecture, security)
