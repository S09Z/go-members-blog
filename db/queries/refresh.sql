-- name: LockMember :exec
-- Held to the end of the transaction. NO KEY UPDATE does not block inserts that
-- only reference the member.
SELECT id FROM members WHERE id = sqlc.arg(id) FOR NO KEY UPDATE;

-- name: CreateRefreshToken :exec
INSERT INTO refresh_tokens (token_hash, family_id, member_id, expires_at, created_at)
VALUES (sqlc.arg(token_hash), sqlc.arg(family_id), sqlc.arg(member_id), sqlc.arg(expires_at), sqlc.arg(created_at));

-- name: GetRefreshTokenByHash :one
SELECT * FROM refresh_tokens WHERE token_hash = sqlc.arg(token_hash);

-- name: MarkRefreshTokenUsed :one
UPDATE refresh_tokens SET used_at = sqlc.arg(used_at)
WHERE token_hash = sqlc.arg(token_hash) AND used_at IS NULL AND expires_at > sqlc.arg(now)
RETURNING *;

-- name: SetRefreshTokenSuccessor :one
-- used_at moves to the latest rotation of the token.
UPDATE refresh_tokens SET successor_hash = sqlc.arg(successor_hash), used_at = sqlc.arg(used_at)
WHERE token_hash = sqlc.arg(token_hash) AND used_at IS NOT NULL AND superseded_at IS NULL
RETURNING *;

-- name: SupersedeRefreshToken :one
UPDATE refresh_tokens SET superseded_at = sqlc.arg(superseded_at)
WHERE token_hash = sqlc.arg(token_hash) AND used_at IS NULL AND superseded_at IS NULL
RETURNING *;

-- name: DeleteRefreshFamily :exec
DELETE FROM refresh_tokens WHERE family_id = sqlc.arg(family_id);

-- name: DeleteRefreshTokensForMember :exec
DELETE FROM refresh_tokens WHERE member_id = sqlc.arg(member_id);
