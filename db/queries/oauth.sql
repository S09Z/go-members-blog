-- name: CreateOAuthAccount :exec
INSERT INTO oauth_accounts (member_id, provider, provider_user_id)
VALUES (sqlc.arg(member_id), sqlc.arg(provider), sqlc.arg(provider_user_id));

-- name: GetOAuthAccount :one
SELECT * FROM oauth_accounts
WHERE provider = sqlc.arg(provider) AND provider_user_id = sqlc.arg(provider_user_id);

-- name: GetMemberIDByOAuthAccount :one
SELECT member_id FROM oauth_accounts
WHERE provider = sqlc.arg(provider) AND provider_user_id = sqlc.arg(provider_user_id);
