-- name: GetAdminCredentials :one
SELECT id, slug, name, admin_passcode_hash
FROM tenants WHERE slug = $1;

-- name: CreateAdminSession :exec
INSERT INTO admin_sessions (tenant_id, token_hash, expires_at)
VALUES ($1, $2, $3);

-- name: GetAdminSession :one
SELECT tenants.id, tenants.slug, tenants.name, admin_sessions.expires_at
FROM admin_sessions
JOIN tenants ON tenants.id = admin_sessions.tenant_id
WHERE admin_sessions.token_hash = $1;

-- name: DeleteAdminSession :exec
DELETE FROM admin_sessions WHERE token_hash = $1;
