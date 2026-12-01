# 4. Migrations run from CI, not at app start

Status: accepted (2026-12-01)

## Context
On Vercel, many short-lived function instances start in parallel, can start
during a deploy, and must not race each other applying DDL. Preview and
production use separate Neon branches.

## Decision
Goose migrations are embedded for local development only (`APP_ENV=development`
applies them at startup). Preview databases are migrated by the CI
`migrate-preview` job on same-repo pull requests; production is migrated by
`deploy.yml` before `vercel deploy --prod`. Migrations must be forward-only and
additive so the previous deployment keeps working while the new one rolls out.

## Consequences
- A destructive change needs a two-step (expand, then contract) rollout.
- Deploy fails before shipping code if a migration fails.
- CI needs `PREVIEW_DATABASE_URL` and `PROD_DATABASE_URL` secrets.
