-- +goose Up
CREATE TABLE members (
    id                uuid        PRIMARY KEY,
    email             text        NOT NULL,
    email_verified_at timestamptz,
    password_hash     text,
    name              text,
    avatar_url        text,
    stripe_customer_id text,
    created_at        timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX members_email_lower_idx ON members (lower(email));

CREATE TABLE sessions (
    token_hash bytea       PRIMARY KEY,
    member_id  uuid        NOT NULL REFERENCES members (id) ON DELETE CASCADE,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL
);
CREATE INDEX sessions_member_id_idx ON sessions (member_id);

CREATE TABLE email_tokens (
    token_hash bytea       PRIMARY KEY,
    member_id  uuid        NOT NULL REFERENCES members (id) ON DELETE CASCADE,
    purpose    text        NOT NULL CHECK (purpose IN ('verify', 'reset')),
    expires_at timestamptz NOT NULL,
    used_at    timestamptz
);
CREATE INDEX email_tokens_member_id_idx ON email_tokens (member_id);

-- +goose Down
DROP TABLE email_tokens;
DROP TABLE sessions;
DROP TABLE members;
