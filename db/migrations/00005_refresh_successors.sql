-- +goose Up
-- successor_hash names the token that replaced a used one; superseded_at marks a
-- token that was replaced before anyone presented it. Tokens used before this
-- migration have no successor recorded.
ALTER TABLE refresh_tokens
    ADD COLUMN successor_hash bytea,
    ADD COLUMN superseded_at  timestamptz;
-- A sign-in now ends 30 days after it began, however often it was renewed. 720
-- hours, so that the session time zone cannot change the length.
UPDATE refresh_tokens AS t SET expires_at = LEAST(t.expires_at, f.began_at + interval '720 hours')
FROM (SELECT family_id, min(created_at) AS began_at FROM refresh_tokens GROUP BY family_id) AS f
WHERE t.family_id = f.family_id;

-- +goose Down
-- The shortened expiry times are not restored.
-- The earlier code knows nothing of superseded_at and would accept such a token.
-- Marking it used makes that code treat it as reused.
UPDATE refresh_tokens SET used_at = superseded_at WHERE superseded_at IS NOT NULL;
ALTER TABLE refresh_tokens
    DROP COLUMN successor_hash,
    DROP COLUMN superseded_at;
