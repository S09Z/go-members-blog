# Member Blog

Personal blog (Go) built to learn **member subscriptions (Stripe)** and
**OAuth / social sign-in** by writing both by hand. Read the context first:

@docs/context.md

## Rules (always loaded)

@.claude/rules/karpathy-guidelines.md
@.claude/rules/architecture.md
@.claude/rules/security.md

## Where things are

- Spec (approved): `docs/superpowers/specs/2026-12-01-member-blog-design.md`
- Plans: `docs/superpowers/plans/` — roadmap is `…-00-roadmap.md`; work one plan at a time, task by task
- Decisions: `docs/adr/`; security tracker: `docs/security/asvs.md`

## Commands

```bash
make dev              # compose up + air live reload
make generate         # templ + sqlc + tailwind (generated code is committed)
make check-generated  # fails if generated files are stale
make test             # go test -race ./...
make lint             # golangci-lint (depguard enforces layers)
make vuln             # govulncheck
```

## Working agreement

- Follow the plan's task steps in order: failing test → see it fail → minimal code → see it pass → commit.
- Conventional Commits. Never commit `.env`, secrets, or Stripe/GitHub keys.
- If the spec and the code disagree, stop and say so; don't silently pick one.
- When a plan task is finished, update the "Status" section of `docs/context.md`.
