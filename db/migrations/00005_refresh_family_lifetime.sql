-- +goose Up
-- A sign-in now ends 30 days after it began, however often it was renewed. 720
-- hours, so that the session time zone cannot change the length.
UPDATE refresh_tokens AS t SET expires_at = LEAST(t.expires_at, f.began_at + interval '720 hours')
FROM (SELECT family_id, min(created_at) AS began_at FROM refresh_tokens GROUP BY family_id) AS f
WHERE t.family_id = f.family_id;

-- +goose Down
-- The shortened expiry times are not restored.
SELECT 1;
