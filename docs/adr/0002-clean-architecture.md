# 2. Clean Architecture per feature

Status: accepted (2026-12-01)

## Context
Auth and billing talk to GitHub, Stripe, mail providers and Postgres. They
need fakes in tests, and a second OAuth provider or mail transport should be
an addition, not a rewrite. The owner chose full Clean Architecture over the
lighter ports-and-adapters option.

## Decision
Each feature has `domain → usecase → repository / delivery/http`; shared
adapters live in `internal/infrastructure`, shared HTTP pieces in
`internal/delivery/http`. Ports are declared in `usecase`. `cmd/*` is the only
composition root. `depguard` rules in `.golangci.yml` enforce the import
direction in CI.

## Consequences
- More folders and small interfaces than a flat layout.
- Use cases are testable with in-memory fakes; OAuth and Stripe flows can be
  tested against fake servers.
- Architecture drift fails the build instead of relying on review.
