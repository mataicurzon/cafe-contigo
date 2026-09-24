-- name: BootstrapTenant :exec
INSERT INTO tenants (
    slug,
    name,
    admin_passcode_hash
) VALUES (
    $1,
    $2,
    $3
)
ON CONFLICT (slug) DO NOTHING;
