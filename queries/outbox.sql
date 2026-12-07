-- name: EnqueueOutboxEvent :one
INSERT INTO outbox_events (organization_id, event_type, idempotency_key, payload)
VALUES ($1, $2, $3, $4)
ON CONFLICT (idempotency_key) DO NOTHING
RETURNING id, organization_id, event_type, idempotency_key, payload, status, attempts, max_attempts, next_attempt_at, last_error, processed_at, created_at;

-- name: ClaimPendingOutboxEvents :many
WITH cte AS (
    SELECT id
    FROM outbox_events
    WHERE status = 'pending' AND next_attempt_at <= now()
    ORDER BY created_at ASC
    LIMIT $1
    FOR UPDATE SKIP LOCKED
)
UPDATE outbox_events o
SET status = 'processing',
    attempts = o.attempts + 1
FROM cte
WHERE o.id = cte.id
RETURNING o.id, o.organization_id, o.event_type, o.idempotency_key, o.payload, o.status, o.attempts, o.max_attempts, o.next_attempt_at, o.last_error, o.processed_at, o.created_at;

-- name: MarkOutboxEventCompleted :exec
UPDATE outbox_events
SET status = 'completed',
    processed_at = now(),
    last_error = ''
WHERE id = $1;

-- name: MarkOutboxEventRetry :exec
UPDATE outbox_events
SET status = CASE WHEN attempts >= max_attempts THEN 'failed' ELSE 'pending' END,
    next_attempt_at = $2,
    last_error = $3
WHERE id = $1;
