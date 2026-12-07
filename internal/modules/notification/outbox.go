package notification

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/khanadnan10/orbit-hr-api/generated/db"
)

// OutboxRecorder enqueues asynchronous events inside an existing database transaction.
type OutboxRecorder struct{}

func NewOutboxRecorder() *OutboxRecorder {
	return &OutboxRecorder{}
}

func (r *OutboxRecorder) Enqueue(ctx context.Context, q db.Querier, orgID *uuid.UUID, eventType, idempotencyKey string, payload map[string]any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal outbox payload: %w", err)
	}
	var pgOrg pgtype.UUID
	if orgID != nil {
		pgOrg = pgtype.UUID{Bytes: *orgID, Valid: true}
	}
	_, err = q.EnqueueOutboxEvent(ctx, db.EnqueueOutboxEventParams{
		OrganizationID: pgOrg,
		EventType:      eventType,
		IdempotencyKey: idempotencyKey,
		Payload:        raw,
	})
	if err != nil {
		return fmt.Errorf("enqueue outbox event: %w", err)
	}
	return nil
}

// EventHandler processes a single claimed outbox event.
type EventHandler interface {
	Handle(ctx context.Context, event db.OutboxEvent) error
}

// LogEventHandler logs outbox events without sensitive data (default local/pilot handler).
type LogEventHandler struct {
	log *slog.Logger
}

func NewLogEventHandler(log *slog.Logger) *LogEventHandler {
	return &LogEventHandler{log: log}
}

func (h *LogEventHandler) Handle(ctx context.Context, event db.OutboxEvent) error {
	h.log.InfoContext(ctx, "processed outbox event",
		slog.String("event_id", event.ID.String()),
		slog.String("event_type", event.EventType),
		slog.String("idempotency_key", event.IdempotencyKey),
		slog.Int("attempts", int(event.Attempts)),
	)
	return nil
}

// Worker polls and processes pending outbox events with bounded retries.
type Worker struct {
	queries *db.Queries
	handler EventHandler
	log     *slog.Logger
}

func NewWorker(pool *pgxpool.Pool, handler EventHandler, log *slog.Logger) *Worker {
	return &Worker{
		queries: db.New(pool),
		handler: handler,
		log:     log,
	}
}

// ProcessBatch claims and processes up to batchSize pending events. Returns count processed.
func (w *Worker) ProcessBatch(ctx context.Context, batchSize int32) (int, error) {
	events, err := w.queries.ClaimPendingOutboxEvents(ctx, batchSize)
	if err != nil {
		return 0, fmt.Errorf("claim outbox events: %w", err)
	}

	for _, ev := range events {
		if err := w.handler.Handle(ctx, ev); err != nil {
			backoff := time.Duration(ev.Attempts*ev.Attempts) * 5 * time.Second
			if backoff > 10*time.Minute {
				backoff = 10 * time.Minute
			}
			_ = w.queries.MarkOutboxEventRetry(ctx, db.MarkOutboxEventRetryParams{
				ID:            ev.ID,
				NextAttemptAt: time.Now().UTC().Add(backoff),
				LastError:     err.Error(),
			})
			w.log.WarnContext(ctx, "outbox event failed; scheduled retry",
				slog.String("event_id", ev.ID.String()),
				slog.Int("attempts", int(ev.Attempts)),
				slog.String("error", err.Error()),
			)
			continue
		}
		if err := w.queries.MarkOutboxEventCompleted(ctx, ev.ID); err != nil {
			return len(events), fmt.Errorf("mark outbox completed: %w", err)
		}
	}
	return len(events), nil
}
