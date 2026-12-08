-- name: UpsertDeviceToken :one
INSERT INTO device_tokens (organization_id, user_id, platform, fcm_token)
VALUES ($1, $2, $3, $4)
ON CONFLICT (user_id, fcm_token) DO UPDATE
SET organization_id = EXCLUDED.organization_id,
    platform = EXCLUDED.platform,
    updated_at = now()
RETURNING id, organization_id, user_id, platform, fcm_token, created_at, updated_at;

-- name: DeleteDeviceToken :exec
DELETE FROM device_tokens
WHERE organization_id = $1 AND user_id = $2 AND fcm_token = $3;

-- name: DeleteDeviceTokenByValue :exec
DELETE FROM device_tokens
WHERE fcm_token = $1;

-- name: ListDeviceTokensByUser :many
SELECT id, organization_id, user_id, platform, fcm_token, created_at, updated_at
FROM device_tokens
WHERE organization_id = $1 AND user_id = $2
ORDER BY updated_at DESC;
