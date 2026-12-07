-- name: CreateEmployee :one
INSERT INTO employees (
    organization_id, user_id, employee_number, full_name, work_email, phone,
    employment_status, joining_date, department_id, designation_id, location_id, reporting_manager_id
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING id, organization_id, user_id, employee_number, full_name, work_email, phone,
          employment_status, joining_date, deactivated_at, department_id, designation_id, location_id, reporting_manager_id,
          created_at, updated_at;

-- name: GetEmployeeByID :one
SELECT id, organization_id, user_id, employee_number, full_name, work_email, phone,
       employment_status, joining_date, deactivated_at, department_id, designation_id, location_id, reporting_manager_id,
       created_at, updated_at
FROM employees
WHERE organization_id = $1 AND id = $2;

-- name: GetEmployeeByUserID :one
SELECT id, organization_id, user_id, employee_number, full_name, work_email, phone,
       employment_status, joining_date, deactivated_at, department_id, designation_id, location_id, reporting_manager_id,
       created_at, updated_at
FROM employees
WHERE organization_id = $1 AND user_id = $2;

-- name: GetEmployeeByIDForUpdate :one
SELECT id, organization_id, user_id, employee_number, full_name, work_email, phone,
       employment_status, joining_date, deactivated_at, department_id, designation_id, location_id, reporting_manager_id,
       created_at, updated_at
FROM employees
WHERE organization_id = $1 AND id = $2
FOR UPDATE;

-- name: GetEmployeeManagerID :one
SELECT reporting_manager_id
FROM employees
WHERE organization_id = $1 AND id = $2;

-- name: UpdateEmployee :one
UPDATE employees
SET full_name = $3,
    work_email = $4,
    phone = $5,
    department_id = $6,
    designation_id = $7,
    location_id = $8,
    reporting_manager_id = $9,
    updated_at = now()
WHERE organization_id = $1 AND id = $2
RETURNING id, organization_id, user_id, employee_number, full_name, work_email, phone,
          employment_status, joining_date, deactivated_at, department_id, designation_id, location_id, reporting_manager_id,
          created_at, updated_at;

-- name: DeactivateEmployee :one
UPDATE employees
SET employment_status = 'deactivated',
    deactivated_at = COALESCE(deactivated_at, now()),
    updated_at = now()
WHERE organization_id = $1 AND id = $2
RETURNING id, organization_id, user_id, employee_number, full_name, work_email, phone,
          employment_status, joining_date, deactivated_at, department_id, designation_id, location_id, reporting_manager_id,
          created_at, updated_at;

-- name: ListEmployees :many
SELECT id, organization_id, user_id, employee_number, full_name, work_email, phone,
       employment_status, joining_date, deactivated_at, department_id, designation_id, location_id, reporting_manager_id,
       created_at, updated_at
FROM employees
WHERE organization_id = $1
  AND (sqlc.narg('status')::text IS NULL OR employment_status = sqlc.narg('status'))
  AND (sqlc.narg('department_id')::uuid IS NULL OR department_id = sqlc.narg('department_id'))
  AND (sqlc.narg('designation_id')::uuid IS NULL OR designation_id = sqlc.narg('designation_id'))
  AND (sqlc.narg('location_id')::uuid IS NULL OR location_id = sqlc.narg('location_id'))
  AND (
    sqlc.narg('query')::text IS NULL
    OR full_name ILIKE '%' || sqlc.narg('query') || '%'
    OR employee_number ILIKE '%' || sqlc.narg('query') || '%'
    OR work_email ILIKE '%' || sqlc.narg('query') || '%'
  )
ORDER BY created_at DESC, id DESC
LIMIT $2 OFFSET $3;

-- name: CreateEmployeeChangeHistory :one
INSERT INTO employee_change_history (
    organization_id, employee_id, changed_by_user_id, field_name, previous_value, new_value, reason
)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, organization_id, employee_id, changed_by_user_id, field_name, previous_value, new_value, reason, created_at;

-- name: ListEmployeeChangeHistory :many
SELECT id, organization_id, employee_id, changed_by_user_id, field_name, previous_value, new_value, reason, created_at
FROM employee_change_history
WHERE organization_id = $1 AND employee_id = $2
ORDER BY created_at DESC, id DESC
LIMIT $3 OFFSET $4;
