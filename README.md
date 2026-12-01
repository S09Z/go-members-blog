# Member Blog

A personal blog (Go) built to learn member subscriptions (Stripe) and OAuth
sign-in by writing both by hand. Start with `docs/context.md`.

```bash
cp .env.example .env
docker compose up -d postgres mailpit
make generate test lint
```
