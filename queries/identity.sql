-- name: CreateUser :one
INSERT INTO users (email, full_name, status, is_platform_operator, email_verified_at)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, email, full_name, status, is_platform_operator, email_verified_at, created_at, updated_at;

-- name: GetUserByEmail :one
SELECT id, email, full_name, status, is_platform_operator, email_verified_at, created_at, updated_at
FROM users
WHERE lower(email) = lower($1);

-- name: GetUserByID :one
SELECT id, email, full_name, status, is_platform_operator, email_verified_at, created_at, updated_at
FROM users
WHERE id = $1;

-- name: ActivateUser :one
UPDATE users
SET status = 'active',
    email_verified_at = COALESCE(email_verified_at, now()),
    updated_at = now()
WHERE id = $1
RETURNING id, email, full_name, status, is_platform_operator, email_verified_at, created_at, updated_at;

-- name: UpsertUserCredential :exec
INSERT INTO user_credentials (user_id, password_hash)
VALUES ($1, $2)
ON CONFLICT (user_id) DO UPDATE
SET password_hash = EXCLUDED.password_hash,
    updated_at = now();

-- name: GetUserCredential :one
SELECT user_id, password_hash, updated_at
FROM user_credentials
WHERE user_id = $1;

-- name: CreateOrganization :one
INSERT INTO organizations (name, slug, timezone, locale, status)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, name, slug, timezone, locale, status, created_at, updated_at;

-- name: GetOrganizationByID :one
SELECT id, name, slug, timezone, locale, status, created_at, updated_at
FROM organizations
WHERE id = $1;

-- name: UpdateOrganizationStatus :one
UPDATE organizations
SET status = $2,
    updated_at = now()
WHERE id = $1
RETURNING id, name, slug, timezone, locale, status, created_at, updated_at;

-- name: CreateMembership :one
INSERT INTO memberships (organization_id, user_id, role, status, invited_by, activated_at)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, organization_id, user_id, role, status, invited_by, activated_at, created_at, updated_at;

-- name: GetMembershipByUserAndOrg :one
SELECT m.id, m.organization_id, m.user_id, m.role, m.status, m.invited_by, m.activated_at, m.created_at, m.updated_at,
       o.status AS organization_status
FROM memberships m
JOIN organizations o ON o.id = m.organization_id
WHERE m.organization_id = $1 AND m.user_id = $2;

-- name: GetMembershipByID :one
SELECT id, organization_id, user_id, role, status, invited_by, activated_at, created_at, updated_at
FROM memberships
WHERE organization_id = $1 AND id = $2;

-- name: ListMembershipsByUser :many
SELECT m.id, m.organization_id, m.user_id, m.role, m.status, m.activated_at,
       o.name AS organization_name, o.slug AS organization_slug, o.status AS organization_status
FROM memberships m
JOIN organizations o ON o.id = m.organization_id
WHERE m.user_id = $1
ORDER BY m.created_at ASC;

-- name: ListMembershipsByOrganization :many
SELECT m.id, m.organization_id, m.user_id, m.role, m.status, m.activated_at, m.created_at,
       u.email, u.full_name
FROM memberships m
JOIN users u ON u.id = m.user_id
WHERE m.organization_id = $1
ORDER BY m.created_at ASC, m.id ASC
LIMIT $2 OFFSET $3;

-- name: UpdateMembershipRoleAndStatus :one
UPDATE memberships
SET role = $3,
    status = $4,
    activated_at = CASE WHEN $4 = 'active' AND activated_at IS NULL THEN now() ELSE activated_at END,
    updated_at = now()
WHERE organization_id = $1 AND id = $2
RETURNING id, organization_id, user_id, role, status, invited_by, activated_at, created_at, updated_at;

-- name: CreateRefreshToken :one
INSERT INTO refresh_tokens (family_id, user_id, token_hash, expires_at)
VALUES ($1, $2, $3, $4)
RETURNING id, family_id, user_id, token_hash, expires_at, used_at, revoked_at, created_at;

-- name: GetRefreshTokenByHashForUpdate :one
SELECT id, family_id, user_id, token_hash, expires_at, used_at, revoked_at, created_at
FROM refresh_tokens
WHERE token_hash = $1
FOR UPDATE;

-- name: MarkRefreshTokenUsed :exec
UPDATE refresh_tokens
SET used_at = now()
WHERE id = $1;

-- name: RevokeRefreshTokenFamily :exec
UPDATE refresh_tokens
SET revoked_at = COALESCE(revoked_at, now())
WHERE family_id = $1;

-- name: RevokeAllUserRefreshTokens :exec
UPDATE refresh_tokens
SET revoked_at = COALESCE(revoked_at, now())
WHERE user_id = $1;

-- name: CreatePasswordReset :one
INSERT INTO password_resets (user_id, token_hash, expires_at)
VALUES ($1, $2, $3)
RETURNING id, user_id, token_hash, expires_at, used_at, created_at;

-- name: GetPasswordResetByTokenHashForUpdate :one
SELECT id, user_id, token_hash, expires_at, used_at, created_at
FROM password_resets
WHERE token_hash = $1
FOR UPDATE;

-- name: MarkPasswordResetUsed :exec
UPDATE password_resets
SET used_at = now()
WHERE id = $1;

-- name: CreateInvitation :one
INSERT INTO invitations (organization_id, membership_id, token_hash, expires_at)
VALUES ($1, $2, $3, $4)
RETURNING id, organization_id, membership_id, token_hash, expires_at, accepted_at, created_at;

-- name: GetInvitationByTokenHashForUpdate :one
SELECT i.id, i.organization_id, i.membership_id, i.token_hash, i.expires_at, i.accepted_at,
       m.user_id, m.role, m.status AS membership_status
FROM invitations i
JOIN memberships m ON m.id = i.membership_id AND m.organization_id = i.organization_id
WHERE i.token_hash = $1
FOR UPDATE;

-- name: MarkInvitationAccepted :exec
UPDATE invitations
SET accepted_at = now()
WHERE id = $1;

-- name: CreateAuditLog :one
INSERT INTO audit_logs (organization_id, actor_user_id, action, resource_type, resource_id, request_id, metadata)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, organization_id, actor_user_id, action, resource_type, resource_id, request_id, metadata, created_at;

-- name: ListAuditLogsByOrganization :many
SELECT id, organization_id, actor_user_id, action, resource_type, resource_id, request_id, metadata, created_at
FROM audit_logs
WHERE organization_id = $1
ORDER BY created_at DESC, id DESC
LIMIT $2 OFFSET $3;
