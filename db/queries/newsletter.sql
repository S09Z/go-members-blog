-- name: UpsertNewsletterOptIn :exec
-- Opting in again after an opt-out records new consent. Opting in while already
-- opted in changes nothing, so a double submit keeps the original consent time.
INSERT INTO newsletter_optins (member_id, opted_in_at, source)
VALUES (sqlc.arg(member_id), sqlc.arg(opted_in_at), sqlc.arg(source))
ON CONFLICT (member_id) DO UPDATE
SET opted_in_at = EXCLUDED.opted_in_at, opted_out_at = NULL, source = EXCLUDED.source
WHERE newsletter_optins.opted_out_at IS NOT NULL;

-- name: OptOutNewsletter :exec
-- No row, or already out: nothing to do, and the first opt-out time is kept.
UPDATE newsletter_optins SET opted_out_at = sqlc.arg(opted_out_at)
WHERE member_id = sqlc.arg(member_id) AND opted_out_at IS NULL;

-- name: IsNewsletterSubscribed :one
SELECT EXISTS (
    SELECT 1 FROM newsletter_optins WHERE member_id = sqlc.arg(member_id) AND opted_out_at IS NULL
) AS subscribed;

-- name: ListNewsletterRecipients :many
-- Opted in, not opted out, email verified. Only the columns a send needs.
SELECT m.id, m.email, m.name, m.email_verified_at, m.created_at
FROM newsletter_optins o
JOIN members m ON m.id = o.member_id
WHERE o.opted_out_at IS NULL AND m.email_verified_at IS NOT NULL
ORDER BY m.created_at, m.id;

-- name: ClaimNewsletterSend :execrows
-- Inserts only if the member is still opted in and nobody claimed this post for
-- them yet. 1 row = claimed, 0 = skip.
INSERT INTO newsletter_sends (post_slug, member_id, claimed_at)
SELECT sqlc.arg(post_slug)::text, sqlc.arg(member_id)::uuid, sqlc.arg(claimed_at)::timestamptz
WHERE EXISTS (
    SELECT 1 FROM newsletter_optins
    WHERE member_id = sqlc.arg(member_id)::uuid AND opted_out_at IS NULL
)
ON CONFLICT (post_slug, member_id) DO NOTHING;

-- name: ReleaseNewsletterSend :exec
DELETE FROM newsletter_sends WHERE post_slug = sqlc.arg(post_slug) AND member_id = sqlc.arg(member_id);
