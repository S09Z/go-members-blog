# Newsletter — Design (Plan 5)

Date: 2026-12-04
Status: **approved by owner 2026-12-04**
Builds on: `2026-12-01-member-blog-design.md`, on the `development` branch.

Items marked *(my call)* were not discussed with the owner. Change them freely.

## Intent

Members who verified their email can opt in to receive posts by email. The
owner sends one post with one command. Consent is recorded (PDPA) and every
email can be unsubscribed from in one click. A daily job removes expired
credentials from the database.

## Goals

- Opt in / opt out from `/account`, recording time and source.
- `newsletter send <slug>`, run by the owner from GitHub Actions.
- The email carries the **full post** as plain text. Members who may not read
  the post (Free member, `paid` post) get the excerpt and a link.
- One-click unsubscribe without signing in (RFC 8058).
- Running the same send again does not email anyone twice.
- Daily cleanup of expired rows.

## Non-goals

- Anonymous sign-up, HTML email, open/click tracking, scheduling, automatic
  send on publish, bounce/complaint webhooks, retries by a queue.
- Privacy policy page and account deletion. The main spec asks for both under
  PDPA, but no plan in the roadmap holds them. They stay an **open item** and
  should be done before real members receive mail.

## Anti-goals

- Any paid-post body reaching someone who may not read it.
- Mail to someone who opted out or never verified their email.
- A link scanner unsubscribing a member by following a link.

## Constraints

- Plan 4 (billing) does not exist: every member is Free today. The paid branch
  is proven by tests with a fake paid member.
- Plans 2 and 3 are on `development`, not `main`. This work branches from
  `development`; it cannot be verified in production until that chain ships.
- Resend: default limit 10 requests/second per team; over it, HTTP 429
  ([docs](https://resend.com/docs/api-reference/rate-limit)). The Free plan
  also has a daily quota (number not confirmed).
- Vercel Cron: `GET` on the production deployment only, with
  `Authorization: Bearer $CRON_SECRET`; Hobby allows once a day, ±59 minutes;
  no retry, and a run may occasionally be delivered twice
  ([docs](https://vercel.com/docs/cron-jobs/manage-cron-jobs)).

## Approaches

| Approach | Trade-off | Outcome |
|---|---|---|
| CLI sends one member at a time, claiming a row in `newsletter_sends` first | Safe to rerun, works with Mailpit, every step visible. A crash between claim and send loses that one email | **Chosen by owner** |
| Outbox table drained by a cron worker | Automatic retry, many recipients; needs queue state, locking, an endpoint, and moves sending into Vercel | Rejected |
| Resend Broadcasts | Least code; opt-in state lives in two places, no Mailpit, the mechanism is hidden | Rejected |

Email content: full post (**chosen by owner**) over excerpt-only for everyone.

## Design

New feature `internal/newsletter/{domain,usecase,repository/postgres,delivery/http}`.

### Data

```
newsletter_optins (member_id PK → members ON DELETE CASCADE,
                   opted_in_at, opted_out_at NULL, source)
newsletter_sends  (post_slug, member_id → members ON DELETE CASCADE,
                   claimed_at, PRIMARY KEY (post_slug, member_id))
```

Opting in again sets a new `opted_in_at` and source and clears `opted_out_at`.
Only the latest consent is kept, as in the main spec.

### Opt-in

- `POST /account/newsletter` with the wanted state (`on` or `off`), not a
  flip, so a double submit is harmless. htmx swaps the section; without
  JavaScript it redirects to `/account`.
- Acts only on the member from the session. Opting in requires a verified
  email; an unverified member sees why the control is unavailable, and the
  server refuses the request too.
- The text next to the control says what will be sent and that it can be
  stopped at any time. Source is `account`.

### Unsubscribe

- Token: `base64url(member_id) "." base64url(HMAC-SHA256(NEWSLETTER_SECRET,
  "newsletter-unsubscribe:v1:" + member_id))`. It only unsubscribes. It does
  not expire, so links in old mail keep working. Compare in constant time.
- `GET /unsubscribe?token=…` shows a confirm page and changes nothing.
- `POST /unsubscribe?token=…` opts out. It serves both the confirm button and
  the mail provider's one-click POST, which has no cookie, `Origin` or
  `Sec-Fetch-Site`; a test must prove the CSRF middleware lets it through.
- A valid token always gets the same success page, whether the member was
  subscribed, already out, or deleted. A bad token gets 400.
- The token is never logged (the request logger already records paths only).

### Sending

`go run ./cmd/newsletter send <slug>`

```
load post (unknown slug → exit with error, nothing sent)
recipients = opted in, not opted out, email verified
for each recipient:
    claim: insert (slug, member) only if still opted in and no row exists
           not inserted → skip
    view = post usecase Read(slug, member)      # the same rule as the website
    send (full body or excerpt + link)
    send failed → delete the claim, count it, continue
    wait 200 ms
print sent / skipped / failed; exit non-zero if anything failed
```

- The body comes from the post's Markdown source (front matter removed), so
  the post entity gains that field and `Read` must strip it together with the
  HTML when the viewer may not read the post.
- Each mail: subject = title; link to the post; why the reader gets it; the
  unsubscribe link; `List-Unsubscribe: <url>` and
  `List-Unsubscribe-Post: List-Unsubscribe=One-Click`.
- Resend gets `Idempotency-Key: newsletter/<slug>/<member_id>` *(my call)*. If
  a send times out after Resend accepted it, the claim is deleted and a rerun
  could mail twice; the key prevents that **for 24 hours only**.
- Stop after 5 failures in a row *(my call)*, for example when the daily quota
  is used up. Rerun later to send the rest.
- A claim left by a crashed run means that member is skipped. To resend,
  delete the row by hand.
- Interrupting the run still releases the claim of a send that failed.
- Logs hold counts and member IDs, never addresses, bodies or tokens.

### Mail adapters *(my call)*

The existing `Message` gains optional unsubscribe-URL and idempotency-key
fields. SMTP and Resend adapters write the headers, with the same CR/LF check
as other header values. Auth mail is unchanged.

### GitHub Actions *(my call on details)*

`.github/workflows/newsletter.yml`: `workflow_dispatch` with input `slug`, runs
only from `main`, one run at a time. The input reaches the shell through an
environment variable, never by interpolation into the script. Dispatch it
after the deploy containing the post has finished, or the links will 404.
Actions are pinned by commit SHA.

### Cleanup cron

- `GET /internal/cron/cleanup`, scheduled in `vercel.json` once a day
  (`0 19 * * *`, about 02:00 Bangkok).
- Requires `Authorization: Bearer <CRON_SECRET>`, compared in constant time;
  otherwise 401. Without `CRON_SECRET` the route is not mounted. It never runs
  the session middleware.
- Deletes expired `sessions`, `refresh_tokens` and `email_tokens`. Used but
  unexpired refresh tokens stay: reuse detection needs them.
- Also deletes `rate_limits` windows older than 24 hours *(my call; the main
  spec names only sessions and tokens)*.
- Safe to run twice.

### Configuration *(my call)*

| Variable | Needed by | Rule |
|---|---|---|
| `NEWSLETTER_SECRET` | server, CLI | required everywhere, at least 32 bytes, **same value** in Vercel and GitHub for production |
| `CRON_SECRET` | server | required in production, at least 16 characters |

The CLI loads its own smaller config (database, base URL, mail, newsletter
secret) so it does not demand OAuth credentials. Names go in `.env.example`;
`docker compose` passes them through. **Set the Vercel variables before this
reaches `main`**, or the app will not start. GitHub also needs
`RESEND_API_KEY`, `MAIL_FROM`, `BASE_URL`; `PROD_DATABASE_URL` already exists.

## Done when

- Against Mailpit: opt in → send → one mail with both headers → one-click POST
  → the next send skips that member.
- Tests show: a Free member's mail for a `paid` post contains no body text; a
  second run sends nothing; a failed send is retried by the next run;
  unverified and opted-out members get nothing; `GET /unsubscribe` changes
  nothing; a tampered token is refused; cron without the secret is refused.
- `make test`, `make lint`, `make check-generated` pass.
- `docs/security/asvs.md` has rows for the new routes; `docs/context.md` is
  updated, including the open items above.
- Owner check after deploy: a real Resend mail keeps both `List-Unsubscribe`
  headers (their docs allow custom headers but do not name these) and Gmail
  shows the unsubscribe button.

## Left to the builder

Names and file layout inside the layers, migration number, query shapes, how
the account page gets the opt-in state across features, page wording.
