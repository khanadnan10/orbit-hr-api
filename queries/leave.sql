-- name: CreateLeaveType :one
INSERT INTO leave_types (
    organization_id, code, name, is_paid, allow_half_day, allow_negative_balance,
    max_days_per_year, exclude_weekends, exclude_holidays
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id, organization_id, code, name, is_paid, allow_half_day, allow_negative_balance,
          max_days_per_year, exclude_weekends, exclude_holidays, is_active, created_at, updated_at;

-- name: ListLeaveTypes :many
SELECT id, organization_id, code, name, is_paid, allow_half_day, allow_negative_balance,
       max_days_per_year, exclude_weekends, exclude_holidays, is_active, created_at, updated_at
FROM leave_types
WHERE organization_id = $1
ORDER BY code ASC, id ASC
LIMIT $2 OFFSET $3;

-- name: GetLeaveTypeByID :one
SELECT id, organization_id, code, name, is_paid, allow_half_day, allow_negative_balance,
       max_days_per_year, exclude_weekends, exclude_holidays, is_active, created_at, updated_at
FROM leave_types
WHERE organization_id = $1 AND id = $2;

-- name: CreateHoliday :one
INSERT INTO holidays (organization_id, location_id, holiday_date, name, is_optional)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, organization_id, location_id, holiday_date, name, is_optional, created_at;

-- name: ListHolidays :many
SELECT id, organization_id, location_id, holiday_date, name, is_optional, created_at
FROM holidays
WHERE organization_id = $1
  AND holiday_date >= $2
  AND holiday_date <= $3
ORDER BY holiday_date ASC, id ASC;

-- name: UpsertLeaveBalanceGrant :one
INSERT INTO leave_balances (organization_id, employee_id, leave_type_id, year, available_days)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (organization_id, employee_id, leave_type_id, year) DO UPDATE
SET available_days = leave_balances.available_days + EXCLUDED.available_days,
    updated_at = now()
RETURNING id, organization_id, employee_id, leave_type_id, year, available_days, pending_days, used_days, updated_at;

-- name: GetLeaveBalanceForUpdate :one
SELECT id, organization_id, employee_id, leave_type_id, year, available_days, pending_days, used_days, updated_at
FROM leave_balances
WHERE organization_id = $1 AND employee_id = $2 AND leave_type_id = $3 AND year = $4
FOR UPDATE;

-- name: ListLeaveBalancesByEmployee :many
SELECT b.id, b.organization_id, b.employee_id, b.leave_type_id, b.year, b.available_days, b.pending_days, b.used_days, b.updated_at,
       lt.code AS leave_type_code, lt.name AS leave_type_name
FROM leave_balances b
JOIN leave_types lt ON lt.id = b.leave_type_id AND lt.organization_id = b.organization_id
WHERE b.organization_id = $1 AND b.employee_id = $2 AND b.year = $3
ORDER BY lt.code ASC;

-- name: UpdateLeaveBalanceAmounts :one
UPDATE leave_balances
SET available_days = $5,
    pending_days = $6,
    used_days = $7,
    updated_at = now()
WHERE organization_id = $1 AND employee_id = $2 AND leave_type_id = $3 AND year = $4
RETURNING id, organization_id, employee_id, leave_type_id, year, available_days, pending_days, used_days, updated_at;

-- name: CreateLeaveBalanceLedger :one
INSERT INTO leave_balance_ledger (
    organization_id, employee_id, leave_type_id, year, entry_type, delta_days,
    reference_type, reference_id, reason, actor_user_id
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING id, organization_id, employee_id, leave_type_id, year, entry_type, delta_days,
          reference_type, reference_id, reason, actor_user_id, created_at;

-- name: GetLeaveRequestByIdempotencyKey :one
SELECT id, organization_id, employee_id, leave_type_id, start_date, end_date, is_half_day, days_count,
       reason, status, idempotency_key, decided_by_user_id, decided_at, decision_reason, created_at, updated_at
FROM leave_requests
WHERE organization_id = $1 AND employee_id = $2 AND idempotency_key = $3;

-- name: CountOverlappingLeaveRequests :one
SELECT COUNT(*)
FROM leave_requests
WHERE organization_id = $1
  AND employee_id = $2
  AND status IN ('pending', 'approved')
  AND start_date <= $4
  AND end_date >= $3;

-- name: CreateLeaveRequest :one
INSERT INTO leave_requests (
    organization_id, employee_id, leave_type_id, start_date, end_date, is_half_day,
    days_count, reason, status, idempotency_key
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'pending', $9)
RETURNING id, organization_id, employee_id, leave_type_id, start_date, end_date, is_half_day, days_count,
          reason, status, idempotency_key, decided_by_user_id, decided_at, decision_reason, created_at, updated_at;

-- name: GetLeaveRequestByID :one
SELECT id, organization_id, employee_id, leave_type_id, start_date, end_date, is_half_day, days_count,
       reason, status, idempotency_key, decided_by_user_id, decided_at, decision_reason, created_at, updated_at
FROM leave_requests
WHERE organization_id = $1 AND id = $2;

-- name: GetLeaveRequestByIDForUpdate :one
SELECT id, organization_id, employee_id, leave_type_id, start_date, end_date, is_half_day, days_count,
       reason, status, idempotency_key, decided_by_user_id, decided_at, decision_reason, created_at, updated_at
FROM leave_requests
WHERE organization_id = $1 AND id = $2
FOR UPDATE;

-- name: DecideLeaveRequest :one
UPDATE leave_requests
SET status = $3,
    decided_by_user_id = $4,
    decided_at = now(),
    decision_reason = $5,
    updated_at = now()
WHERE organization_id = $1 AND id = $2
RETURNING id, organization_id, employee_id, leave_type_id, start_date, end_date, is_half_day, days_count,
          reason, status, idempotency_key, decided_by_user_id, decided_at, decision_reason, created_at, updated_at;

-- name: ListLeaveRequests :many
SELECT id, organization_id, employee_id, leave_type_id, start_date, end_date, is_half_day, days_count,
       reason, status, idempotency_key, decided_by_user_id, decided_at, decision_reason, created_at, updated_at
FROM leave_requests
WHERE organization_id = $1
  AND (sqlc.narg('employee_id')::uuid IS NULL OR employee_id = sqlc.narg('employee_id'))
  AND (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status'))
ORDER BY created_at DESC, id DESC
LIMIT $2 OFFSET $3;
