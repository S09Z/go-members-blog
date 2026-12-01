-- name: IncrementRateLimit :one
INSERT INTO rate_limits (key, window_start, count)
VALUES (sqlc.arg(key), sqlc.arg(window_start), 1)
ON CONFLICT (key, window_start) DO UPDATE SET count = rate_limits.count + 1
RETURNING count;

-- name: DeleteRateLimitsBefore :exec
DELETE FROM rate_limits WHERE window_start < sqlc.arg(before);
