-- +goose Up
CREATE TABLE newsletter_optins (
    member_id    uuid        PRIMARY KEY REFERENCES members (id) ON DELETE CASCADE,
    opted_in_at  timestamptz NOT NULL,
    opted_out_at timestamptz,
    source       text        NOT NULL
);

CREATE TABLE newsletter_sends (
    post_slug  text        NOT NULL,
    member_id  uuid        NOT NULL REFERENCES members (id) ON DELETE CASCADE,
    claimed_at timestamptz NOT NULL,
    PRIMARY KEY (post_slug, member_id)
);
CREATE INDEX newsletter_sends_member_id_idx ON newsletter_sends (member_id);

-- +goose Down
DROP TABLE newsletter_sends;
DROP TABLE newsletter_optins;
