-- name: GetExpenseClaimByIdempotencyKey :one
SELECT id, organization_id, employee_id, category, amount, currency, expense_date, description,
       receipt_document_id, status, idempotency_key, decided_by_user_id, decided_at, decision_reason, created_at, updated_at
FROM expense_claims
WHERE organization_id = $1 AND employee_id = $2 AND idempotency_key = $3;

-- name: CreateExpenseClaim :one
INSERT INTO expense_claims (
    organization_id, employee_id, category, amount, currency, expense_date, description, receipt_document_id, idempotency_key
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id, organization_id, employee_id, category, amount, currency, expense_date, description,
          receipt_document_id, status, idempotency_key, decided_by_user_id, decided_at, decision_reason, created_at, updated_at;

-- name: GetExpenseClaimForUpdate :one
SELECT id, organization_id, employee_id, category, amount, currency, expense_date, description,
       receipt_document_id, status, idempotency_key, decided_by_user_id, decided_at, decision_reason, created_at, updated_at
FROM expense_claims
WHERE organization_id = $1 AND id = $2
FOR UPDATE;

-- name: DecideExpenseClaim :one
UPDATE expense_claims
SET status = $3,
    decided_by_user_id = $4,
    decided_at = now(),
    decision_reason = $5,
    updated_at = now()
WHERE organization_id = $1 AND id = $2
RETURNING id, organization_id, employee_id, category, amount, currency, expense_date, description,
          receipt_document_id, status, idempotency_key, decided_by_user_id, decided_at, decision_reason, created_at, updated_at;

-- name: ListExpenseClaims :many
SELECT id, organization_id, employee_id, category, amount, currency, expense_date, description,
       receipt_document_id, status, idempotency_key, decided_by_user_id, decided_at, decision_reason, created_at, updated_at
FROM expense_claims
WHERE organization_id = $1
  AND (sqlc.narg('employee_id')::uuid IS NULL OR employee_id = sqlc.narg('employee_id'))
  AND (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status'))
ORDER BY created_at DESC, id DESC
LIMIT $2 OFFSET $3;
