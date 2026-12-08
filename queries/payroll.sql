-- name: DeactivateEmployeeSalaryStructures :exec
UPDATE salary_structures
SET is_active = false
WHERE organization_id = $1 AND employee_id = $2 AND is_active = true;

-- name: CreateSalaryStructure :one
INSERT INTO salary_structures (
    organization_id, employee_id, currency, basic_amount, hra_amount, allowances_amount, deductions_amount, effective_from, is_active
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, true)
RETURNING id, organization_id, employee_id, currency, basic_amount, hra_amount, allowances_amount, deductions_amount, effective_from, is_active, created_at;

-- name: ListEmployeeSalaryStructures :many
SELECT id, organization_id, employee_id, currency, basic_amount, hra_amount, allowances_amount, deductions_amount, effective_from, is_active, created_at
FROM salary_structures
WHERE organization_id = $1 AND employee_id = $2
ORDER BY effective_from DESC, created_at DESC;

-- name: ListActiveSalaryStructuresByOrg :many
SELECT s.id, s.organization_id, s.employee_id, s.currency, s.basic_amount, s.hra_amount, s.allowances_amount, s.deductions_amount
FROM salary_structures s
JOIN employees e ON e.id = s.employee_id AND e.organization_id = s.organization_id
WHERE s.organization_id = $1 AND s.is_active = true AND e.employment_status = 'active';

-- name: CreatePayrollRun :one
INSERT INTO payroll_runs (organization_id, year, month, status)
VALUES ($1, $2, $3, 'draft')
RETURNING id, organization_id, year, month, status, finalized_by_user_id, finalized_at, created_at;

-- name: GetPayrollRunForUpdate :one
SELECT id, organization_id, year, month, status, finalized_by_user_id, finalized_at, created_at
FROM payroll_runs
WHERE organization_id = $1 AND id = $2
FOR UPDATE;

-- name: FinalizePayrollRun :one
UPDATE payroll_runs
SET status = 'finalized',
    finalized_by_user_id = $3,
    finalized_at = now()
WHERE organization_id = $1 AND id = $2
RETURNING id, organization_id, year, month, status, finalized_by_user_id, finalized_at, created_at;

-- name: CreatePayslip :one
INSERT INTO payslips (
    organization_id, payroll_run_id, employee_id, currency, gross_amount, deductions_amount, net_amount
)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, organization_id, payroll_run_id, employee_id, currency, gross_amount, deductions_amount, net_amount, created_at;

-- name: ListPayslips :many
SELECT id, organization_id, payroll_run_id, employee_id, currency, gross_amount, deductions_amount, net_amount, created_at
FROM payslips
WHERE organization_id = $1
  AND (sqlc.narg('employee_id')::uuid IS NULL OR employee_id = sqlc.narg('employee_id'))
  AND (sqlc.narg('payroll_run_id')::uuid IS NULL OR payroll_run_id = sqlc.narg('payroll_run_id'))
ORDER BY created_at DESC, id DESC
LIMIT $2 OFFSET $3;
