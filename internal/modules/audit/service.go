package audit

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/khanadnan10/orbit-hr-api/generated/db"
	httpx "github.com/khanadnan10/orbit-hr-api/internal/platform/http"
)

// Entry describes an auditable action. Metadata must never contain secrets, passwords, or tokens.
type Entry struct {
	OrganizationID *uuid.UUID
	ActorUserID    *uuid.UUID
	Action         string
	ResourceType   string
	ResourceID     string
	Metadata       map[string]any
}

// Recorder writes append-only audit logs.
type Recorder struct{}

func NewRecorder() *Recorder {
	return &Recorder{}
}

// Record inserts an audit log row using the provided Querier (typically a transaction).
func (r *Recorder) Record(ctx context.Context, q db.Querier, e Entry) error {
	metaBytes := []byte("{}")
	if len(e.Metadata) > 0 {
		var err error
		metaBytes, err = json.Marshal(e.Metadata)
		if err != nil {
			return fmt.Errorf("marshal audit metadata: %w", err)
		}
	}

	var orgID pgtype.UUID
	if e.OrganizationID != nil {
		orgID = pgtype.UUID{Bytes: *e.OrganizationID, Valid: true}
	}
	var actorID pgtype.UUID
	if e.ActorUserID != nil {
		actorID = pgtype.UUID{Bytes: *e.ActorUserID, Valid: true}
	}

	_, err := q.CreateAuditLog(ctx, db.CreateAuditLogParams{
		OrganizationID: orgID,
		ActorUserID:    actorID,
		Action:         e.Action,
		ResourceType:   e.ResourceType,
		ResourceID:     e.ResourceID,
		RequestID:      httpx.RequestIDFromContext(ctx),
		Metadata:       metaBytes,
	})
	if err != nil {
		return fmt.Errorf("insert audit log: %w", err)
	}
	return nil
}

// ListByOrganization returns tenant-scoped audit logs.
func (r *Recorder) ListByOrganization(ctx context.Context, q db.Querier, orgID uuid.UUID, limit, offset int32) ([]db.AuditLog, error) {
	return q.ListAuditLogsByOrganization(ctx, db.ListAuditLogsByOrganizationParams{
		OrganizationID: pgtype.UUID{Bytes: orgID, Valid: true},
		Limit:          limit,
		Offset:         offset,
	})
}
