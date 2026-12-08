-- name: CreateJobPosting :one
INSERT INTO job_postings (organization_id, title, department_id, location_id, employment_type, status)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, organization_id, title, department_id, location_id, employment_type, status, created_at, updated_at;

-- name: GetJobPostingByID :one
SELECT id, organization_id, title, department_id, location_id, employment_type, status, created_at, updated_at
FROM job_postings
WHERE organization_id = $1 AND id = $2;

-- name: ListJobPostings :many
SELECT id, organization_id, title, department_id, location_id, employment_type, status, created_at, updated_at
FROM job_postings
WHERE organization_id = $1
  AND (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status'))
ORDER BY created_at DESC, id DESC
LIMIT $2 OFFSET $3;

-- name: CreateCandidate :one
INSERT INTO candidates (organization_id, job_posting_id, full_name, email, phone, stage)
VALUES ($1, $2, $3, $4, $5, 'applied')
RETURNING id, organization_id, job_posting_id, full_name, email, phone, stage, hired_employee_id, created_at, updated_at;

-- name: GetCandidateForUpdate :one
SELECT id, organization_id, job_posting_id, full_name, email, phone, stage, hired_employee_id, created_at, updated_at
FROM candidates
WHERE organization_id = $1 AND id = $2
FOR UPDATE;

-- name: UpdateCandidateStage :one
UPDATE candidates
SET stage = $3,
    hired_employee_id = COALESCE($4, hired_employee_id),
    updated_at = now()
WHERE organization_id = $1 AND id = $2
RETURNING id, organization_id, job_posting_id, full_name, email, phone, stage, hired_employee_id, created_at, updated_at;

-- name: ListCandidates :many
SELECT id, organization_id, job_posting_id, full_name, email, phone, stage, hired_employee_id, created_at, updated_at
FROM candidates
WHERE organization_id = $1
  AND (sqlc.narg('job_posting_id')::uuid IS NULL OR job_posting_id = sqlc.narg('job_posting_id'))
  AND (sqlc.narg('stage')::text IS NULL OR stage = sqlc.narg('stage'))
ORDER BY created_at DESC, id DESC
LIMIT $2 OFFSET $3;
