# 1. Go standard library, templ and htmx

Status: accepted (2026-12-01)

## Context
The project exists to learn session auth, OAuth and Stripe subscriptions by
writing them by hand. The owner is comfortable with Go and bored of Next.js.
A framework that hides routing, cookies and middleware would hide the very
mechanisms being learned.

## Decision
Go ≥ 1.25 with the standard-library `net/http` router (method + path
patterns), templ for type-checked server-rendered HTML, htmx for small
interactions, Postgres via pgx + sqlc + goose. No web framework.

## Consequences
- Every request, header and cookie is visible in our own code.
- Single origin, server-rendered: session cookies need no CORS or token
  juggling.
- More plumbing is written by hand (middleware, error mapping, forms).
- `http.CrossOriginProtection` (Go 1.25+) replaces hand-rolled CSRF tokens.
