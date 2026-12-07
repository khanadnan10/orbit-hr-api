-- name: CreateDepartment :one
INSERT INTO departments (organization_id, name, code)
VALUES ($1, $2, $3)
RETURNING id, organization_id, name, code, is_active, created_at, updated_at;

-- name: ListDepartments :many
SELECT id, organization_id, name, code, is_active, created_at, updated_at
FROM departments
WHERE organization_id = $1
ORDER BY name ASC, id ASC
LIMIT $2 OFFSET $3;

-- name: GetDepartmentByID :one
SELECT id, organization_id, name, code, is_active, created_at, updated_at
FROM departments
WHERE organization_id = $1 AND id = $2;

-- name: CreateDesignation :one
INSERT INTO designations (organization_id, name, level)
VALUES ($1, $2, $3)
RETURNING id, organization_id, name, level, is_active, created_at, updated_at;

-- name: ListDesignations :many
SELECT id, organization_id, name, level, is_active, created_at, updated_at
FROM designations
WHERE organization_id = $1
ORDER BY level ASC, name ASC, id ASC
LIMIT $2 OFFSET $3;

-- name: GetDesignationByID :one
SELECT id, organization_id, name, level, is_active, created_at, updated_at
FROM designations
WHERE organization_id = $1 AND id = $2;

-- name: CreateLocation :one
INSERT INTO locations (organization_id, name, city, state, country, timezone)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, organization_id, name, city, state, country, timezone, is_active, created_at, updated_at;

-- name: ListLocations :many
SELECT id, organization_id, name, city, state, country, timezone, is_active, created_at, updated_at
FROM locations
WHERE organization_id = $1
ORDER BY name ASC, id ASC
LIMIT $2 OFFSET $3;

-- name: GetLocationByID :one
SELECT id, organization_id, name, city, state, country, timezone, is_active, created_at, updated_at
FROM locations
WHERE organization_id = $1 AND id = $2;
