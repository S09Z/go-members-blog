# Email + Password Auth — Phases and Sub-tasks

Split of `2026-12-01-02-email-password-auth.md` (Tasks 1–11) into three phases.
Each sub-task is one branch, named `phase-<phase>-<letter>`, and each branch
builds on the one before it (a later task needs the earlier task's code). The
sub-task branches are stacked, so `phase-N-x` contains every sub-task that
comes before it.

Commits were built on `feat/email-password-auth`; each sub-task branch carries
the same commit(s) cherry-picked onto `development`.

## Phase 1 — Data, domain and infrastructure

| Sub-task | Plan task | Branch | Commit(s) | Delivers |
|---|---|---|---|---|
| phase-1-a | 1 | `phase-1-a` | 8392a0c | members, sessions, email_tokens tables; sqlc queries |
| phase-1-b | 2 | `phase-1-b` | 1bbc73b | email, password policy and token domain rules |
| phase-1-c | 3 | `phase-1-c` | de1ee68, 0f40116 | argon2id hasher, HIBP client, parameter bounds |
| phase-1-d | 4 | `phase-1-d` | 39bd360 | Postgres repositories for members, sessions, tokens |

## Phase 2 — Use cases, mail and HTTP

| Sub-task | Plan task | Branch | Commit(s) | Delivers |
|---|---|---|---|---|
| phase-2-a | 5 | `phase-2-a` | 2e01ce8, 2f795c4 | sign-up, sign-in, verify, sessions, reset use cases |
| phase-2-b | 6 | `phase-2-b` | 3ac2765 | SMTP (Mailpit) and Resend mailer adapters, mail config |
| phase-2-c | 7 | `phase-2-c` | 3fcb991 | session middleware, auth rate limits |
| phase-2-d | 8 | `phase-2-d` | f707ef7 | sign-up, verify, sign-in, sign-out, reset pages and routes |

## Phase 3 — Account, verification and hardening

| Sub-task | Plan task | Branch | Commit(s) | Delivers |
|---|---|---|---|---|
| phase-3-a | 9 | `phase-3-a` | 8bd1f0d | account page and resend-verification route |
| phase-3-b | 10 | `phase-3-b` | 3e6fa33 | end-to-end auth flow test, ASVS tracker rows |
| phase-3-c | 11 | `phase-3-c` | 7d9a93c, 2a5f174 | regenerated Tailwind CSS, context status and owner to-dos |

## Status

- Built and reviewed as one branch: `feat/email-password-auth`.
- Gate: tests pass, lint 0 issues, `check-generated` passes, `vuln` fails on
  the pinned go1.26.0 toolchain (owner decision; see `docs/context.md`).
- Not merged into `development` or `main`. Each sub-task branch is pushed for
  review.
