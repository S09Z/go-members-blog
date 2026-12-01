# Project context

Read this first in every session. Update **Status** when a plan task finishes.

## What this is

A personal blog about subscription fatigue and people rebuilding paid apps
(budget trackers, baby-tracking tools) themselves. The blog is a vehicle: the
owner's real goal is to **learn, by writing them by hand**:

1. a member subscription system (sign-up, one paid tier, payment status via
   webhooks, content gating), and
2. social sign-in with OAuth (GitHub), alongside email + password.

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
| Sign-in | Hand-written GitHub OAuth (state + PKCE, no oauth2 lib) + email/password (argon2id, verify email, reset). Link accounts on shared **verified** email. Passkeys = phase 2 |
| Subscription | Free + one monthly Paid plan, Stripe **test mode**. Access granted only by verified webhooks |
| Content | Markdown posts, `access: public | members | paid`, embedded with `go:embed`. Gated pages show the excerpt only |
| Newsletter | Members only, opt-in from account page, PDPA consent recorded, sent by a GitHub Actions job |
| Proxy / deploy | Caddy locally (`https://blog.localhost`); Vercel in production (Go preset), Resend for mail; migrations via GitHub Actions before deploy; GitHub sign-in disabled on Preview |
| Standards | OWASP Top 10:2025, ASVS 5.0 (L2 auth/session/OAuth, L1 access/input), RFC 9700, NIST 800-63B, PDPA, PCI via Stripe Checkout only |
| Process | GitHub Flow, CI, Dependabot, Conventional Commits, ADRs |

## Status

- [x] Design spec approved
- [x] Roadmap (7 plans) and Plan 1 (Foundation) written
- [ ] Plan 1 — Foundation: not started (execution method not yet chosen)
- [ ] Plans 2–7: not yet written (written one at a time, after the previous ships)

Recommended execution: **Native** for Plan 1; **subagent-driven** for the
auth and billing plans (2–4).

## Open items / owner to-dos

- GitHub repo name (`owner/name`) — nothing is pushed yet; **this container is
  ephemeral, so push before the session ends**. Module path is `memberblog`
  until the repo name is known.
- Vercel project, Neon (prod + preview branches), Resend account + verified
  domain, two GitHub OAuth Apps (local, production), Stripe test account with
  one monthly Price, Stripe CLI.
- Confirm Vercel's Go runtime status (labelled Beta in some docs) when
  wiring deployment.

## Domain glossary

- **Member** — a signed-in person; has a **Tier** (`free` | `paid`).
- **Access** — a post's visibility: `public`, `members`, `paid`.
- **Opt-in** — a member's consent to receive the newsletter.
- **Ports** — interfaces declared in `usecase`, implemented by adapters.

## Reference

- Spec: `docs/superpowers/specs/2026-12-01-member-blog-design.md`
- Plans: `docs/superpowers/plans/`
- Rules for agents: `.claude/rules/` (Karpathy guidelines, architecture, security)
