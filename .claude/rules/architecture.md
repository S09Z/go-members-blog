# Architecture rules (Clean Architecture, per feature)

```
delivery/http ─┐
repository ────┼──▶ usecase ──▶ domain
infrastructure ┘
```

Dependencies point inward only. Enforced by `depguard` in `.golangci.yml`;
if lint fails on an import, fix the design, don't weaken the rule.

- `internal/<feature>/domain` — entities, value objects, pure rules, domain
  errors. **Standard library only** (plus other features' `domain`). No
  `context`, no I/O, no JSON/DB tags.
- `internal/<feature>/usecase` — application services + the **ports**
  (interfaces) they need. Never imports `net/http`, pgx, `repository`,
  `delivery` or `infrastructure`.
- `internal/<feature>/repository/postgres` — implements repository ports
  with sqlc-generated code.
- `internal/<feature>/delivery/http` — handlers, forms + validation, templ
  views. Package name `<feature>http`. No SQL, no business decisions.
- `internal/infrastructure/*` — adapters for external systems (GitHub,
  Stripe, mail, HIBP, DB pool, rate limiter, config, clock).
- `internal/delivery/http` — router, middleware, `httperr` (the **only**
  place domain errors become HTTP statuses), shared views, static assets.
- `cmd/*` — composition roots; the only place that imports everything.

## Go conventions

- Standard-library routing (`"GET /posts/{slug}"`); no web framework.
- Constructors take dependencies; no globals, no `init()` wiring.
- `context.Context` first on anything doing I/O. Wrap errors with
  `fmt.Errorf("verb noun: %w", err)`. Don't panic for expected failures.
- Ports are small (1–3 methods) and declared where they are consumed.
- Cross-feature calls go through the other feature's **usecase**, never its
  repository.
- Names: no `utils`, `helpers`, `common`.
- Tests: table-driven, next to the code, hand-written fakes over mocks.
- Generated code (templ, sqlc, Tailwind CSS) is committed and never edited by
  hand; run `make generate`.
- Nothing reads or writes the filesystem at runtime (Vercel): use `go:embed`.
