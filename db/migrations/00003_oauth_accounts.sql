-- +goose Up
CREATE TABLE oauth_accounts (
    member_id        uuid        NOT NULL REFERENCES members (id) ON DELETE CASCADE,
    provider         text        NOT NULL CHECK (provider IN ('github', 'google')),
    provider_user_id text        NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (provider, provider_user_id)
);
CREATE INDEX oauth_accounts_member_id_idx ON oauth_accounts (member_id);

-- +goose Down
DROP TABLE oauth_accounts;
