-- name: CreatePlan :one
INSERT INTO plans (code, name, monthly_price, currency, max_employees, features)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, code, name, monthly_price, currency, max_employees, features, is_active, created_at, updated_at;

-- name: ListPlans :many
SELECT id, code, name, monthly_price, currency, max_employees, features, is_active, created_at, updated_at
FROM plans
ORDER BY monthly_price ASC, code ASC;

-- name: UpsertSubscription :one
INSERT INTO subscriptions (organization_id, plan_id, status, current_period_start, current_period_end)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (organization_id) DO UPDATE
SET plan_id = EXCLUDED.plan_id,
    status = EXCLUDED.status,
    current_period_start = EXCLUDED.current_period_start,
    current_period_end = EXCLUDED.current_period_end,
    updated_at = now()
RETURNING id, organization_id, plan_id, status, current_period_start, current_period_end, created_at, updated_at;

-- name: GetSubscriptionByOrganization :one
SELECT s.id, s.organization_id, s.plan_id, s.status, s.current_period_start, s.current_period_end, s.created_at, s.updated_at,
       p.code AS plan_code, p.name AS plan_name, p.monthly_price, p.currency, p.max_employees, p.features
FROM subscriptions s
JOIN plans p ON p.id = s.plan_id
WHERE s.organization_id = $1;

-- name: CreateSupportAccessGrant :one
INSERT INTO support_access_grants (organization_id, operator_user_id, reason, expires_at)
VALUES ($1, $2, $3, $4)
RETURNING id, organization_id, operator_user_id, reason, expires_at, revoked_at, created_at;

-- name: RevokeSupportAccessGrant :one
UPDATE support_access_grants
SET revoked_at = COALESCE(revoked_at, now())
WHERE id = $1
RETURNING id, organization_id, operator_user_id, reason, expires_at, revoked_at, created_at;
