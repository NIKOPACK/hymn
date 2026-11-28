-- name: AcquireRegistrationBootstrapLock :exec
SELECT pg_advisory_xact_lock(7281901);

-- name: CreateUser :one
INSERT INTO hymn.users (email, display_name, password_hash)
VALUES ($1, $2, $3)
RETURNING id, email, display_name, password_hash, created_at;

-- name: GetUserByEmail :one
SELECT id, email, display_name, password_hash, created_at
FROM hymn.users
WHERE email = $1;

-- name: GetUserByID :one
SELECT id, email, display_name, password_hash, created_at
FROM hymn.users
WHERE id = $1;

-- name: CountUsers :one
SELECT count(*)
FROM hymn.users;

-- name: CreateSession :one
INSERT INTO hymn.sessions (user_id, token_hash, expires_at)
VALUES ($1, $2, $3)
RETURNING id, user_id, token_hash, expires_at, created_at;

-- name: GetSessionWithUser :one
SELECT s.id AS session_id,
       s.user_id,
       s.expires_at,
       u.email,
       u.display_name,
       u.created_at AS user_created_at
FROM hymn.sessions s
JOIN hymn.users u ON u.id = s.user_id
WHERE s.token_hash = $1
  AND s.expires_at > now();

-- name: DeleteSessionByTokenHash :exec
DELETE FROM hymn.sessions
WHERE token_hash = $1;

-- name: DeleteExpiredSessions :exec
DELETE FROM hymn.sessions
WHERE expires_at <= now();
