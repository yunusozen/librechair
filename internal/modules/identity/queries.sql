-- name: CreateUser :one
INSERT INTO users (email, password_hash, first_name, last_name, title, affiliation, country)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE email = $1;

-- name: GetUserByID :one
SELECT * FROM users WHERE id = $1;

-- name: UpdateProfile :one
UPDATE users SET first_name = $2, last_name = $3, title = $4, affiliation = $5, country = $6, orcid = $7, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: SetPassword :exec
UPDATE users SET password_hash = $2, updated_at = now() WHERE id = $1;

-- name: MarkEmailVerified :exec
UPDATE users SET email_verified_at = now(), updated_at = now() WHERE id = $1 AND email_verified_at IS NULL;

-- name: TouchLogin :exec
UPDATE users SET last_login_at = now() WHERE id = $1;

-- name: SetSiteAdmin :exec
UPDATE users SET is_site_admin = $2, email_verified_at = COALESCE(email_verified_at, now()) WHERE id = $1;

-- name: CreateSession :exec
INSERT INTO sessions (id, user_id, user_agent, ip, expires_at) VALUES ($1, $2, $3, $4, $5);

-- name: GetSessionUser :one
SELECT u.*, s.last_seen_at AS session_last_seen
FROM sessions s JOIN users u ON u.id = s.user_id
WHERE s.id = $1 AND s.expires_at > now() AND u.is_active;

-- name: TouchSession :exec
UPDATE sessions SET last_seen_at = now(), expires_at = $2 WHERE id = $1;

-- name: DeleteSession :exec
DELETE FROM sessions WHERE id = $1;

-- name: DeleteUserSessionsExcept :exec
DELETE FROM sessions WHERE user_id = $1 AND id <> $2;

-- name: DeleteExpiredSessions :exec
DELETE FROM sessions WHERE expires_at < now();

-- name: CreateUserToken :exec
INSERT INTO user_tokens (token_hash, user_id, purpose, expires_at) VALUES ($1, $2, $3, $4);

-- name: InvalidateUserTokens :exec
UPDATE user_tokens SET used_at = now() WHERE user_id = $1 AND purpose = $2 AND used_at IS NULL;

-- name: ConsumeUserToken :one
UPDATE user_tokens SET used_at = now()
WHERE token_hash = $1 AND purpose = $2 AND used_at IS NULL AND expires_at > now()
RETURNING user_id;

-- name: GetUsersByIDs :many
SELECT * FROM users WHERE id = ANY(@ids::uuid[]);

-- name: ListSiteAdminEmails :many
SELECT email FROM users WHERE is_site_admin AND is_active ORDER BY email;

-- name: ListAdminUsers :many
SELECT id, email, first_name, last_name, title, affiliation, country, is_site_admin, is_active, email_verified_at, created_at, last_login_at
FROM users
WHERE sqlc.arg(search)::text = '' OR strpos(lower(first_name || ' ' || last_name || ' ' || email::text || ' ' || affiliation || ' ' || country), lower(sqlc.arg(search)::text)) > 0
ORDER BY created_at DESC, id DESC
LIMIT 51 OFFSET sqlc.arg(page_offset)::integer;
