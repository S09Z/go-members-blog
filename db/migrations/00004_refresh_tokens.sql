-- +goose Up
CREATE TABLE refresh_tokens (
    token_hash bytea       PRIMARY KEY,
    family_id  uuid        NOT NULL,
    member_id  uuid        NOT NULL REFERENCES members (id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL,
    used_at    timestamptz,
    created_at timestamptz NOT NULL
);
CREATE INDEX refresh_tokens_family_id_idx ON refresh_tokens (family_id);
CREATE INDEX refresh_tokens_member_id_idx ON refresh_tokens (member_id);

ALTER TABLE sessions ADD COLUMN family_id uuid;
-- Sessions issued under the 30-day sliding rule get the new 15-minute limit.
UPDATE sessions SET expires_at = LEAST(expires_at, now() + interval '15 minutes');

-- +goose Down
-- The shortened expiry times are not restored.
ALTER TABLE sessions DROP COLUMN family_id;
DROP TABLE refresh_tokens;
