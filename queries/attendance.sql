-- name: GetAttendanceEventByIdempotencyKey :one
SELECT id, organization_id, employee_id, event_type, occurred_at, attendance_date, timezone, source, idempotency_key, created_at
FROM attendance_events
WHERE organization_id = $1 AND employee_id = $2 AND idempotency_key = $3;

-- name: CreateAttendanceEvent :one
INSERT INTO attendance_events (
    organization_id, employee_id, event_type, occurred_at, attendance_date, timezone, source, idempotency_key
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id, organization_id, employee_id, event_type, occurred_at, attendance_date, timezone, source, idempotency_key, created_at;

-- name: UpsertAttendanceDayEmpty :exec
INSERT INTO attendance_days (organization_id, employee_id, attendance_date, timezone)
VALUES ($1, $2, $3, $4)
ON CONFLICT (organization_id, employee_id, attendance_date) DO NOTHING;

-- name: GetAttendanceDayForUpdate :one
SELECT id, organization_id, employee_id, attendance_date, timezone, first_check_in_at, last_check_out_at, worked_minutes, status, updated_at
FROM attendance_days
WHERE organization_id = $1 AND employee_id = $2 AND attendance_date = $3
FOR UPDATE;

-- name: UpdateAttendanceDay :one
UPDATE attendance_days
SET first_check_in_at = $4,
    last_check_out_at = $5,
    worked_minutes = $6,
    status = $7,
    updated_at = now()
WHERE organization_id = $1 AND employee_id = $2 AND attendance_date = $3
RETURNING id, organization_id, employee_id, attendance_date, timezone, first_check_in_at, last_check_out_at, worked_minutes, status, updated_at;

-- name: ListAttendanceDays :many
SELECT id, organization_id, employee_id, attendance_date, timezone, first_check_in_at, last_check_out_at, worked_minutes, status, updated_at
FROM attendance_days
WHERE organization_id = $1
  AND (sqlc.narg('employee_id')::uuid IS NULL OR employee_id = sqlc.narg('employee_id'))
  AND attendance_date >= $2
  AND attendance_date <= $3
ORDER BY attendance_date DESC, id DESC
LIMIT $4 OFFSET $5;

-- name: CreateAttendanceCorrection :one
INSERT INTO attendance_corrections (
    organization_id, employee_id, attendance_date, requested_check_in_at, requested_check_out_at, reason
)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, organization_id, employee_id, attendance_date, requested_check_in_at, requested_check_out_at,
          reason, status, decided_by_user_id, decided_at, decision_reason, created_at, updated_at;

-- name: GetAttendanceCorrectionForUpdate :one
SELECT id, organization_id, employee_id, attendance_date, requested_check_in_at, requested_check_out_at,
       reason, status, decided_by_user_id, decided_at, decision_reason, created_at, updated_at
FROM attendance_corrections
WHERE organization_id = $1 AND id = $2
FOR UPDATE;

-- name: GetAttendanceCorrectionByID :one
SELECT id, organization_id, employee_id, attendance_date, requested_check_in_at, requested_check_out_at,
       reason, status, decided_by_user_id, decided_at, decision_reason, created_at, updated_at
FROM attendance_corrections
WHERE organization_id = $1 AND id = $2;

-- name: DecideAttendanceCorrection :one
UPDATE attendance_corrections
SET status = $3,
    decided_by_user_id = $4,
    decided_at = now(),
    decision_reason = $5,
    updated_at = now()
WHERE organization_id = $1 AND id = $2
RETURNING id, organization_id, employee_id, attendance_date, requested_check_in_at, requested_check_out_at,
          reason, status, decided_by_user_id, decided_at, decision_reason, created_at, updated_at;

-- name: ListAttendanceCorrections :many
SELECT id, organization_id, employee_id, attendance_date, requested_check_in_at, requested_check_out_at,
       reason, status, decided_by_user_id, decided_at, decision_reason, created_at, updated_at
FROM attendance_corrections
WHERE organization_id = $1
  AND (sqlc.narg('employee_id')::uuid IS NULL OR employee_id = sqlc.narg('employee_id'))
  AND (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status'))
ORDER BY created_at DESC, id DESC
LIMIT $2 OFFSET $3;
