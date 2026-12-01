# 3. Caddy locally, Vercel's edge in production

Status: accepted (2026-12-01)

## Context
`Secure` cookies, HSTS and `X-Forwarded-For` handling should behave the same
in development as in production. Vercel terminates TLS and proxies requests to
the Go function.

## Decision
Locally, Caddy serves `https://blog.localhost` (internal CA) and proxies to the
app, overwriting `X-Forwarded-For`; the app is not published to the host. In
production Vercel is the proxy. The app trusts `X-Forwarded-For` only when
`TRUST_PROXY_HEADERS=true`. Security headers are set by the app; the proxy
adds only HSTS.

## Consequences
- Developers trust Caddy's local root certificate once.
- Compose and Caddy could not be run in the authoring environment (no Docker
  daemon); they were validated with `docker compose config` and the server was
  exercised directly over HTTP. First run on a Docker host is the real test.
