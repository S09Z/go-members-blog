# Environment and deployment guide

Checked against `development` on 2026-12-07. Nothing has been deployed yet, so
the production steps are untested.

## Rules

- Real values live only in `.env` (git-ignored), Vercel and GitHub secrets.
  Never in a commit, a chat or a command line that stays in shell history.
- Local, Preview and Production each get their own database and keys.
- Production is deployed only by `.github/workflows/deploy.yml`
  (CI on `main` passes → `goose up` → `vercel deploy`). `vercel.json` stops
  Vercel from deploying `main` by itself.
- Migrations are forward-only and additive. Roll back code, not the schema.

## Environment variables (application)

The server exits at startup when a required one is missing.

| Name | Local | Preview | Production | Notes |
|---|---|---|---|---|
| `APP_ENV` | `development` | `preview` | `production` | required, no default |
| `BASE_URL` | `https://blog.localhost` | a fixed preview URL | `https://<domain>` | required; no trailing slash; used in mail links and OAuth redirects |
| `DATABASE_URL` | local Postgres | Neon preview branch | Neon main branch | required; secret |
| `TRUST_PROXY_HEADERS` | `true` behind Caddy, `false` without | `true` | `true` | default `false` |
| `MAIL_DRIVER` | `smtp` | `resend` | `resend` | `smtp` is accepted in production but is not meant for it |
| `MAIL_FROM` | `blog@blog.localhost` | verified sender | verified sender | required; domain must be verified in Resend |
| `SMTP_ADDR` | `localhost:1025` (`mailpit:1025` in compose) | — | — | required for `smtp` |
| `RESEND_API_KEY` | — | secret | secret | required for `resend`; one key per environment |
| `GITHUB_CLIENT_ID` / `_SECRET` | local OAuth App | — | production OAuth App | required unless `preview` |
| `GOOGLE_CLIENT_ID` / `_SECRET` | local OAuth client | — | production OAuth client | required unless `preview` |
| `PORT` | `8080` | set by Vercel | set by Vercel | do not set on Vercel |

`TEST_DATABASE_URL` is for tests only. Point it at a throwaway database.

## GitHub repository secrets

| Name | Used by | Value |
|---|---|---|
| `PROD_DATABASE_URL` | Deploy, `migrate` | Neon production, **direct** (not pooled) |
| `PREVIEW_DATABASE_URL` | CI, `migrate-preview` | Neon preview branch, direct |
| `VERCEL_TOKEN` | Deploy | Vercel account token, with an expiry |
| `VERCEL_ORG_ID` | Deploy | `orgId` from `.vercel/project.json` |
| `VERCEL_PROJECT_ID` | Deploy | `projectId` from the same file |

## Checklist A: local

- [ ] `cp .env.example .env`
- [ ] GitHub OAuth App (local): callback `https://blog.localhost/auth/github/callback`
- [ ] Google OAuth client (local, type Web): redirect `https://blog.localhost/auth/google/callback`
- [ ] Put the four OAuth values in `.env`
- [ ] `docker compose up --build`
- [ ] `https://blog.localhost/healthz` answers (the certificate is from Caddy's local CA)
- [ ] Sign up, read the mail at `http://localhost:8025`, verify, sign in, reset the password
- [ ] Sign in with GitHub, then with Google (`@gmail.com` or Workspace account)

## Checklist B: accounts and services

- [ ] Domain chosen
- [ ] Neon project: production branch and preview branch; copy the pooled and the direct connection string of each (`sslmode=require`)
- [ ] Resend: domain verified (SPF, DKIM); one API key for production, one for preview
- [ ] Vercel project linked to `S09Z/go-members-blog`, Framework Preset **Go** (beta; it builds `cmd/server/main.go`, Go version from `go.mod`)
- [ ] Domain added to the Vercel project and DNS resolving
- [ ] GitHub OAuth App (production): callback `https://<domain>/auth/github/callback`
- [ ] Google OAuth client (production): redirect `https://<domain>/auth/google/callback`
- [ ] Google consent screen: scopes `openid email`; while it is in "Testing", add each person who will sign in as a test user

## Checklist C: configure

- [ ] Vercel env vars for **Production** (table above), `DATABASE_URL` = pooled string
- [ ] Vercel env vars for **Preview**
- [ ] `vercel link` in a local checkout, to read the two ids (`.vercel/` is git-ignored)
- [ ] Five GitHub secrets set. `gh secret set NAME` prompts for the value
- [ ] Before `PREVIEW_DATABASE_URL`: merge #52 into #45. Both `development` and #45 have a migration numbered 00005, and the preview database is shared by all PRs
- [ ] Protect `main`: require `generate`, `test`, `lint`, `vuln`, `secrets` (it is unprotected today)

## Checklist D: first deploy

- [ ] Checklists B and C are complete (a missing variable stops the app at startup)
- [ ] Review the diff `main...development`, auth changes first
- [ ] Merge `development` into `main` by PR
- [ ] CI on `main` passes; Deploy: `migrate` then `deploy` pass
- [ ] If Deploy failed on configuration: fix it and re-run the failed run

## Checklist E: after each deploy

- [ ] `/healthz` answers on the production domain
- [ ] Response headers include `Strict-Transport-Security` (the app does not set it; it relies on Vercel)
- [ ] Sign up with a real mailbox; verification and reset mail arrive and link to the production domain
- [ ] GitHub and Google sign-in work
- [ ] Cookies are `__Host-session` and `__Host-refresh`, `Secure`, `HttpOnly`
- [ ] Rate limit sees the real client: sign-in attempts from one network do not block another
- [ ] Vercel logs show no password, token or mail address
- [ ] A Preview deployment starts and shows no GitHub or Google buttons

## When something fails

| Symptom | Likely cause |
|---|---|
| goose tries a local Unix socket | the database URL secret is empty |
| `found duplicate migration version` | two migrations share a number |
| `missing migrations before current version` | a lower number merged after a higher one was applied |
| App exits with `load config: …` | the named variable is missing or wrong for that environment |
| OAuth `redirect_uri` mismatch | `BASE_URL` differs from the registered callback |
| Prepared statement errors with the pooled string | add `default_query_exec_mode=exec` to `DATABASE_URL` |

## Rollback

1. Vercel dashboard → Deployments → promote the previous production deployment.
2. Leave the schema as it is. Migration 00005 only shortens refresh token
   expiry, and older code works with it.
3. Fix forward through a PR; the next push to `main` deploys again.

## Known gaps

- Real GitHub and Google sign-in, Resend, Neon and the Vercel build are untried.
- Expired sessions and tokens are not cleaned up.
- Some auth log lines use Go's default logger, not the app's JSON logger.
