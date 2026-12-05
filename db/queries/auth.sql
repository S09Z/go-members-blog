-- name: CreateMember :one
INSERT INTO members (id, email, password_hash, name, avatar_url)
VALUES (sqlc.arg(id), sqlc.arg(email), sqlc.narg(password_hash), sqlc.narg(name), sqlc.narg(avatar_url))
RETURNING *;

-- name: GetMemberByEmail :one
SELECT * FROM members WHERE lower(email) = lower(sqlc.arg(email));

-- name: GetMemberByID :one
SELECT * FROM members WHERE id = sqlc.arg(id);

-- name: SetEmailVerified :exec
UPDATE members SET email_verified_at = sqlc.arg(verified_at)
WHERE id = sqlc.arg(id) AND email_verified_at IS NULL;

-- name: UpdatePasswordHash :exec
UPDATE members SET password_hash = sqlc.arg(password_hash) WHERE id = sqlc.arg(id);

-- name: CreateSession :exec
INSERT INTO sessions (token_hash, member_id, family_id, expires_at, created_at)
VALUES (sqlc.arg(token_hash), sqlc.arg(member_id), sqlc.arg(family_id), sqlc.arg(expires_at), sqlc.arg(created_at));

-- name: GetSessionByHash :one
SELECT * FROM sessions WHERE token_hash = sqlc.arg(token_hash) AND expires_at > sqlc.arg(now);

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token_hash = sqlc.arg(token_hash);

-- name: DeleteSessionFamily :exec
-- member_id is there for its index.
DELETE FROM sessions WHERE member_id = sqlc.arg(member_id) AND family_id = sqlc.arg(family_id);

-- name: DeleteSessionsForMember :exec
DELETE FROM sessions WHERE member_id = sqlc.arg(member_id);

-- name: CreateEmailToken :exec
INSERT INTO email_tokens (token_hash, member_id, purpose, expires_at)
VALUES (sqlc.arg(token_hash), sqlc.arg(member_id), sqlc.arg(purpose), sqlc.arg(expires_at));

-- name: GetEmailTokenByHash :one
SELECT * FROM email_tokens
WHERE token_hash = sqlc.arg(token_hash) AND purpose = sqlc.arg(purpose)
  AND used_at IS NULL AND expires_at > sqlc.arg(now);

-- name: MarkEmailTokenUsed :execrows
UPDATE email_tokens SET used_at = sqlc.arg(used_at)
WHERE token_hash = sqlc.arg(token_hash) AND used_at IS NULL;

-- name: DeleteEmailTokensForMember :exec
DELETE FROM email_tokens WHERE member_id = sqlc.arg(member_id) AND purpose = sqlc.arg(purpose);
