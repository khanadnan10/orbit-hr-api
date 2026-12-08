-- name: CreateReviewCycle :one
INSERT INTO review_cycles (organization_id, name, start_date, end_date, status)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, organization_id, name, start_date, end_date, status, created_at, updated_at;

-- name: ListReviewCycles :many
SELECT id, organization_id, name, start_date, end_date, status, created_at, updated_at
FROM review_cycles
WHERE organization_id = $1
ORDER BY start_date DESC, id DESC
LIMIT $2 OFFSET $3;

-- name: CreatePerformanceGoal :one
INSERT INTO performance_goals (organization_id, review_cycle_id, employee_id, title, description, weight_percent)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, organization_id, review_cycle_id, employee_id, title, description, weight_percent, progress_percent, status, created_at, updated_at;

-- name: GetPerformanceGoalForUpdate :one
SELECT id, organization_id, review_cycle_id, employee_id, title, description, weight_percent, progress_percent, status, created_at, updated_at
FROM performance_goals
WHERE organization_id = $1 AND id = $2
FOR UPDATE;

-- name: UpdatePerformanceGoalProgress :one
UPDATE performance_goals
SET progress_percent = $3,
    status = $4,
    updated_at = now()
WHERE organization_id = $1 AND id = $2
RETURNING id, organization_id, review_cycle_id, employee_id, title, description, weight_percent, progress_percent, status, created_at, updated_at;

-- name: ListPerformanceGoals :many
SELECT id, organization_id, review_cycle_id, employee_id, title, description, weight_percent, progress_percent, status, created_at, updated_at
FROM performance_goals
WHERE organization_id = $1
  AND (sqlc.narg('employee_id')::uuid IS NULL OR employee_id = sqlc.narg('employee_id'))
  AND (sqlc.narg('review_cycle_id')::uuid IS NULL OR review_cycle_id = sqlc.narg('review_cycle_id'))
ORDER BY created_at DESC, id DESC
LIMIT $2 OFFSET $3;

-- name: UpsertSelfPerformanceReview :one
INSERT INTO performance_reviews (
    organization_id, review_cycle_id, employee_id, self_rating, self_comment, self_submitted_at, status
)
VALUES ($1, $2, $3, $4, $5, now(), 'pending_manager')
ON CONFLICT (organization_id, review_cycle_id, employee_id) DO UPDATE
SET self_rating = EXCLUDED.self_rating,
    self_comment = EXCLUDED.self_comment,
    self_submitted_at = now(),
    status = CASE WHEN performance_reviews.status = 'completed' THEN 'completed' ELSE 'pending_manager' END,
    updated_at = now()
RETURNING id, organization_id, review_cycle_id, employee_id, self_rating, self_comment, self_submitted_at,
          manager_rating, manager_comment, reviewed_by_user_id, manager_submitted_at, status, created_at, updated_at;

-- name: UpsertManagerPerformanceReview :one
INSERT INTO performance_reviews (
    organization_id, review_cycle_id, employee_id, manager_rating, manager_comment, reviewed_by_user_id, manager_submitted_at, status
)
VALUES ($1, $2, $3, $4, $5, $6, now(), 'completed')
ON CONFLICT (organization_id, review_cycle_id, employee_id) DO UPDATE
SET manager_rating = EXCLUDED.manager_rating,
    manager_comment = EXCLUDED.manager_comment,
    reviewed_by_user_id = EXCLUDED.reviewed_by_user_id,
    manager_submitted_at = now(),
    status = 'completed',
    updated_at = now()
RETURNING id, organization_id, review_cycle_id, employee_id, self_rating, self_comment, self_submitted_at,
          manager_rating, manager_comment, reviewed_by_user_id, manager_submitted_at, status, created_at, updated_at;

-- name: ListPerformanceReviews :many
SELECT id, organization_id, review_cycle_id, employee_id, self_rating, self_comment, self_submitted_at,
       manager_rating, manager_comment, reviewed_by_user_id, manager_submitted_at, status, created_at, updated_at
FROM performance_reviews
WHERE organization_id = $1
  AND (sqlc.narg('employee_id')::uuid IS NULL OR employee_id = sqlc.narg('employee_id'))
  AND (sqlc.narg('review_cycle_id')::uuid IS NULL OR review_cycle_id = sqlc.narg('review_cycle_id'))
ORDER BY created_at DESC, id DESC
LIMIT $2 OFFSET $3;
