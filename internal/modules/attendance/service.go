package attendance

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/khanadnan10/orbit-hr-api/generated/db"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/audit"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/notification"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/tenancy"
)

var (
	ErrForbidden  = errors.New("forbidden")
	ErrValidation = errors.New("validation failed")
	ErrNotFound   = errors.New("not found")
	ErrConflict   = errors.New("conflict")
)

type EventDTO struct {
	ID             uuid.UUID `json:"id"`
	OrganizationID uuid.UUID `json:"organization_id"`
	EmployeeID     uuid.UUID `json:"employee_id"`
	EventType      string    `json:"event_type"`
	OccurredAt     time.Time `json:"occurred_at"`
	AttendanceDate string    `json:"attendance_date"`
	Timezone       string    `json:"timezone"`
	Source         string    `json:"source"`
	CreatedAt      time.Time `json:"created_at"`
}

type DayDTO struct {
	ID             uuid.UUID  `json:"id"`
	OrganizationID uuid.UUID  `json:"organization_id"`
	EmployeeID     uuid.UUID  `json:"employee_id"`
	AttendanceDate string     `json:"attendance_date"`
	Timezone       string     `json:"timezone"`
	FirstCheckInAt *time.Time `json:"first_check_in_at,omitempty"`
	LastCheckOutAt *time.Time `json:"last_check_out_at,omitempty"`
	WorkedMinutes  int32      `json:"worked_minutes"`
	Status         string     `json:"status"`
}

type CorrectionDTO struct {
	ID                  uuid.UUID  `json:"id"`
	OrganizationID      uuid.UUID  `json:"organization_id"`
	EmployeeID          uuid.UUID  `json:"employee_id"`
	AttendanceDate      string     `json:"attendance_date"`
	RequestedCheckInAt  *time.Time `json:"requested_check_in_at,omitempty"`
	RequestedCheckOutAt *time.Time `json:"requested_check_out_at,omitempty"`
	Reason              string     `json:"reason"`
	Status              string     `json:"status"`
	DecidedByUserID     *uuid.UUID `json:"decided_by_user_id,omitempty"`
	DecidedAt           *time.Time `json:"decided_at,omitempty"`
	DecisionReason      string     `json:"decision_reason,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`
}

// DeriveLocalAttendanceDate converts a UTC instant to the local calendar date in ianaTZ.
func DeriveLocalAttendanceDate(utcInstant time.Time, ianaTZ string) (time.Time, error) {
	loc, err := time.LoadLocation(ianaTZ)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid timezone %q: %w", ianaTZ, err)
	}
	local := utcInstant.UTC().In(loc)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC), nil
}

type Service struct {
	pool    *pgxpool.Pool
	queries *db.Queries
	audit   *audit.Recorder
	outbox  *notification.OutboxRecorder
}

func NewService(pool *pgxpool.Pool, auditRecorder *audit.Recorder, outbox *notification.OutboxRecorder) *Service {
	return &Service{
		pool:    pool,
		queries: db.New(pool),
		audit:   auditRecorder,
		outbox:  outbox,
	}
}

type RecordEventInput struct {
	EmployeeID     uuid.UUID
	EventType      string // check_in | check_out
	OccurredAt     *time.Time
	Source         string
	IdempotencyKey string
}

func (s *Service) RecordEvent(ctx context.Context, tc tenancy.TenantContext, in RecordEventInput) (EventDTO, error) {
	if !tc.HasPermission(tenancy.PermAttendanceWrite) {
		return EventDTO{}, ErrForbidden
	}
	if err := s.requireSelfOrPrivileged(ctx, tc, in.EmployeeID); err != nil {
		return EventDTO{}, err
	}
	if in.EventType != "check_in" && in.EventType != "check_out" {
		return EventDTO{}, fmt.Errorf("%w: event_type must be check_in or check_out", ErrValidation)
	}
	if in.Source == "" {
		in.Source = "api"
	}
	switch in.Source {
	case "api", "mobile", "web":
	default:
		return EventDTO{}, fmt.Errorf("%w: invalid source", ErrValidation)
	}

	occurredAt := time.Now().UTC()
	if in.OccurredAt != nil {
		occurredAt = in.OccurredAt.UTC()
	}

	var idem pgtype.Text
	if k := strings.TrimSpace(in.IdempotencyKey); k != "" {
		idem = pgtype.Text{String: k, Valid: true}
		existing, err := s.queries.GetAttendanceEventByIdempotencyKey(ctx, db.GetAttendanceEventByIdempotencyKeyParams{
			OrganizationID: tc.OrganizationID,
			EmployeeID:     in.EmployeeID,
			IdempotencyKey: idem,
		})
		if err == nil {
			return toEventDTO(existing), nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return EventDTO{}, err
		}
	}

	org, err := s.queries.GetOrganizationByID(ctx, tc.OrganizationID)
	if err != nil {
		return EventDTO{}, err
	}
	tz := org.Timezone
	if tz == "" {
		tz = "Asia/Kolkata"
	}
	attDate, err := DeriveLocalAttendanceDate(occurredAt, tz)
	if err != nil {
		return EventDTO{}, fmt.Errorf("%w: %v", ErrValidation, err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return EventDTO{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)

	if idem.Valid {
		existing, err := qtx.GetAttendanceEventByIdempotencyKey(ctx, db.GetAttendanceEventByIdempotencyKeyParams{
			OrganizationID: tc.OrganizationID,
			EmployeeID:     in.EmployeeID,
			IdempotencyKey: idem,
		})
		if err == nil {
			return toEventDTO(existing), nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return EventDTO{}, err
		}
	}

	pgDate := pgtype.Date{Time: attDate, Valid: true}
	if err := qtx.UpsertAttendanceDayEmpty(ctx, db.UpsertAttendanceDayEmptyParams{
		OrganizationID: tc.OrganizationID,
		EmployeeID:     in.EmployeeID,
		AttendanceDate: pgDate,
		Timezone:       tz,
	}); err != nil {
		return EventDTO{}, mapDBErr(err)
	}

	day, err := qtx.GetAttendanceDayForUpdate(ctx, db.GetAttendanceDayForUpdateParams{
		OrganizationID: tc.OrganizationID,
		EmployeeID:     in.EmployeeID,
		AttendanceDate: pgDate,
	})
	if err != nil {
		return EventDTO{}, fmt.Errorf("lock attendance day: %w", err)
	}

	ev, err := qtx.CreateAttendanceEvent(ctx, db.CreateAttendanceEventParams{
		OrganizationID: tc.OrganizationID,
		EmployeeID:     in.EmployeeID,
		EventType:      in.EventType,
		OccurredAt:     occurredAt,
		AttendanceDate: pgDate,
		Timezone:       tz,
		Source:         in.Source,
		IdempotencyKey: idem,
	})
	if err != nil {
		return EventDTO{}, mapDBErr(err)
	}

	firstIn := day.FirstCheckInAt
	lastOut := day.LastCheckOutAt
	if in.EventType == "check_in" {
		if !firstIn.Valid || occurredAt.Before(firstIn.Time) {
			firstIn = pgtype.Timestamptz{Time: occurredAt, Valid: true}
		}
	} else {
		if !lastOut.Valid || occurredAt.After(lastOut.Time) {
			lastOut = pgtype.Timestamptz{Time: occurredAt, Valid: true}
		}
	}

	workedMins, status := computeDaySummary(firstIn, lastOut, day.Status)
	if _, err := qtx.UpdateAttendanceDay(ctx, db.UpdateAttendanceDayParams{
		OrganizationID: tc.OrganizationID,
		EmployeeID:     in.EmployeeID,
		AttendanceDate: pgDate,
		FirstCheckInAt: firstIn,
		LastCheckOutAt: lastOut,
		WorkedMinutes:  workedMins,
		Status:         status,
	}); err != nil {
		return EventDTO{}, fmt.Errorf("update attendance day: %w", err)
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &tc.OrganizationID,
		ActorUserID:    &tc.UserID,
		Action:         "attendance." + in.EventType,
		ResourceType:   "attendance_event",
		ResourceID:     ev.ID.String(),
		Metadata: map[string]any{
			"employee_id":     in.EmployeeID.String(),
			"attendance_date": attDate.Format("2006-01-02"),
		},
	}); err != nil {
		return EventDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return EventDTO{}, fmt.Errorf("commit tx: %w", err)
	}
	return toEventDTO(ev), nil
}

func (s *Service) ListDays(ctx context.Context, tc tenancy.TenantContext, empID *uuid.UUID, fromDate, toDate string, limit, offset int32) ([]DayDTO, error) {
	if !tc.HasPermission(tenancy.PermAttendanceRead) {
		return nil, ErrForbidden
	}
	if tc.Role == tenancy.RoleEmployee {
		myEmp, err := s.queries.GetEmployeeByUserID(ctx, db.GetEmployeeByUserIDParams{
			OrganizationID: tc.OrganizationID,
			UserID:         pgtype.UUID{Bytes: tc.UserID, Valid: true},
		})
		if err != nil {
			return nil, ErrForbidden
		}
		empID = &myEmp.ID
	}
	from, err := time.Parse("2006-01-02", fromDate)
	if err != nil {
		return nil, fmt.Errorf("%w: from must be YYYY-MM-DD", ErrValidation)
	}
	to, err := time.Parse("2006-01-02", toDate)
	if err != nil {
		return nil, fmt.Errorf("%w: to must be YYYY-MM-DD", ErrValidation)
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}

	rows, err := s.queries.ListAttendanceDays(ctx, db.ListAttendanceDaysParams{
		OrganizationID:   tc.OrganizationID,
		EmployeeID:       toPGUUID(empID),
		AttendanceDate:   pgtype.Date{Time: from, Valid: true},
		AttendanceDate_2: pgtype.Date{Time: to, Valid: true},
		Limit:            limit,
		Offset:           offset,
	})
	if err != nil {
		return nil, err
	}
	out := make([]DayDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, toDayDTO(r))
	}
	return out, nil
}

type RequestCorrectionInput struct {
	EmployeeID          uuid.UUID
	AttendanceDate      string
	RequestedCheckInAt  *time.Time
	RequestedCheckOutAt *time.Time
	Reason              string
}

func (s *Service) RequestCorrection(ctx context.Context, tc tenancy.TenantContext, in RequestCorrectionInput) (CorrectionDTO, error) {
	if !tc.HasPermission(tenancy.PermAttendanceWrite) {
		return CorrectionDTO{}, ErrForbidden
	}
	if err := s.requireSelfOrPrivileged(ctx, tc, in.EmployeeID); err != nil {
		return CorrectionDTO{}, err
	}
	d, err := time.Parse("2006-01-02", in.AttendanceDate)
	if err != nil || strings.TrimSpace(in.Reason) == "" {
		return CorrectionDTO{}, fmt.Errorf("%w: valid attendance_date (YYYY-MM-DD) and reason are required", ErrValidation)
	}
	if in.RequestedCheckInAt == nil && in.RequestedCheckOutAt == nil {
		return CorrectionDTO{}, fmt.Errorf("%w: requested_check_in_at or requested_check_out_at is required", ErrValidation)
	}
	if in.RequestedCheckInAt != nil && in.RequestedCheckOutAt != nil && in.RequestedCheckOutAt.Before(*in.RequestedCheckInAt) {
		return CorrectionDTO{}, fmt.Errorf("%w: requested_check_out_at cannot be before requested_check_in_at", ErrValidation)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return CorrectionDTO{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	row, err := qtx.CreateAttendanceCorrection(ctx, db.CreateAttendanceCorrectionParams{
		OrganizationID:      tc.OrganizationID,
		EmployeeID:          in.EmployeeID,
		AttendanceDate:      pgtype.Date{Time: d, Valid: true},
		RequestedCheckInAt:  toPGTimestamptz(in.RequestedCheckInAt),
		RequestedCheckOutAt: toPGTimestamptz(in.RequestedCheckOutAt),
		Reason:              strings.TrimSpace(in.Reason),
	})
	if err != nil {
		return CorrectionDTO{}, mapDBErr(err)
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &tc.OrganizationID,
		ActorUserID:    &tc.UserID,
		Action:         "attendance_correction.requested",
		ResourceType:   "attendance_correction",
		ResourceID:     row.ID.String(),
	}); err != nil {
		return CorrectionDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return CorrectionDTO{}, fmt.Errorf("commit tx: %w", err)
	}
	return toCorrectionDTO(row), nil
}

func (s *Service) DecideCorrection(ctx context.Context, tc tenancy.TenantContext, correctionID uuid.UUID, decision, reason string) (CorrectionDTO, error) {
	if !tc.HasPermission(tenancy.PermAttendanceApprove) {
		return CorrectionDTO{}, ErrForbidden
	}
	if decision != "approved" && decision != "rejected" {
		return CorrectionDTO{}, fmt.Errorf("%w: decision must be approved or rejected", ErrValidation)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return CorrectionDTO{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	corr, err := qtx.GetAttendanceCorrectionForUpdate(ctx, db.GetAttendanceCorrectionForUpdateParams{
		OrganizationID: tc.OrganizationID,
		ID:             correctionID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CorrectionDTO{}, ErrNotFound
		}
		return CorrectionDTO{}, err
	}

	if corr.Status == decision {
		return toCorrectionDTO(corr), nil
	}
	if corr.Status != "pending" {
		return CorrectionDTO{}, fmt.Errorf("%w: correction is already %s", ErrConflict, corr.Status)
	}

	if decision == "approved" {
		org, err := qtx.GetOrganizationByID(ctx, tc.OrganizationID)
		if err != nil {
			return CorrectionDTO{}, err
		}
		tz := org.Timezone
		if tz == "" {
			tz = "Asia/Kolkata"
		}
		if err := qtx.UpsertAttendanceDayEmpty(ctx, db.UpsertAttendanceDayEmptyParams{
			OrganizationID: tc.OrganizationID,
			EmployeeID:     corr.EmployeeID,
			AttendanceDate: corr.AttendanceDate,
			Timezone:       tz,
		}); err != nil {
			return CorrectionDTO{}, err
		}
		day, err := qtx.GetAttendanceDayForUpdate(ctx, db.GetAttendanceDayForUpdateParams{
			OrganizationID: tc.OrganizationID,
			EmployeeID:     corr.EmployeeID,
			AttendanceDate: corr.AttendanceDate,
		})
		if err != nil {
			return CorrectionDTO{}, err
		}

		firstIn := day.FirstCheckInAt
		if corr.RequestedCheckInAt.Valid {
			firstIn = corr.RequestedCheckInAt
		}
		lastOut := day.LastCheckOutAt
		if corr.RequestedCheckOutAt.Valid {
			lastOut = corr.RequestedCheckOutAt
		}
		workedMins, _ := computeDaySummary(firstIn, lastOut, "regularized")
		if _, err := qtx.UpdateAttendanceDay(ctx, db.UpdateAttendanceDayParams{
			OrganizationID: tc.OrganizationID,
			EmployeeID:     corr.EmployeeID,
			AttendanceDate: corr.AttendanceDate,
			FirstCheckInAt: firstIn,
			LastCheckOutAt: lastOut,
			WorkedMinutes:  workedMins,
			Status:         "regularized",
		}); err != nil {
			return CorrectionDTO{}, err
		}
	}

	decided, err := qtx.DecideAttendanceCorrection(ctx, db.DecideAttendanceCorrectionParams{
		OrganizationID:  tc.OrganizationID,
		ID:              correctionID,
		Status:          decision,
		DecidedByUserID: pgtype.UUID{Bytes: tc.UserID, Valid: true},
		DecisionReason:  strings.TrimSpace(reason),
	})
	if err != nil {
		return CorrectionDTO{}, err
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &tc.OrganizationID,
		ActorUserID:    &tc.UserID,
		Action:         "attendance_correction." + decision,
		ResourceType:   "attendance_correction",
		ResourceID:     correctionID.String(),
	}); err != nil {
		return CorrectionDTO{}, err
	}

	if err := s.outbox.Enqueue(ctx, qtx, &tc.OrganizationID, "attendance.correction."+decision, "att_corr:"+correctionID.String()+":"+decision, map[string]any{
		"correction_id": correctionID.String(),
		"status":        decision,
	}); err != nil {
		return CorrectionDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return CorrectionDTO{}, fmt.Errorf("commit tx: %w", err)
	}
	return toCorrectionDTO(decided), nil
}

func (s *Service) ListCorrections(ctx context.Context, tc tenancy.TenantContext, empID *uuid.UUID, status string, limit, offset int32) ([]CorrectionDTO, error) {
	if !tc.HasPermission(tenancy.PermAttendanceRead) {
		return nil, ErrForbidden
	}
	if tc.Role == tenancy.RoleEmployee {
		myEmp, err := s.queries.GetEmployeeByUserID(ctx, db.GetEmployeeByUserIDParams{
			OrganizationID: tc.OrganizationID,
			UserID:         pgtype.UUID{Bytes: tc.UserID, Valid: true},
		})
		if err != nil {
			return nil, ErrForbidden
		}
		empID = &myEmp.ID
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	var st pgtype.Text
	if strings.TrimSpace(status) != "" {
		st = pgtype.Text{String: strings.TrimSpace(status), Valid: true}
	}
	rows, err := s.queries.ListAttendanceCorrections(ctx, db.ListAttendanceCorrectionsParams{
		OrganizationID: tc.OrganizationID,
		Limit:          limit,
		Offset:         offset,
		EmployeeID:     toPGUUID(empID),
		Status:         st,
	})
	if err != nil {
		return nil, err
	}
	out := make([]CorrectionDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, toCorrectionDTO(r))
	}
	return out, nil
}

func (s *Service) requireSelfOrPrivileged(ctx context.Context, tc tenancy.TenantContext, targetEmployeeID uuid.UUID) error {
	if tc.Role != tenancy.RoleEmployee {
		return nil
	}
	myEmp, err := s.queries.GetEmployeeByUserID(ctx, db.GetEmployeeByUserIDParams{
		OrganizationID: tc.OrganizationID,
		UserID:         pgtype.UUID{Bytes: tc.UserID, Valid: true},
	})
	if err != nil || myEmp.ID != targetEmployeeID {
		return ErrForbidden
	}
	return nil
}

func computeDaySummary(firstIn, lastOut pgtype.Timestamptz, currentStatus string) (int32, string) {
	status := currentStatus
	if status == "" || status == "incomplete" {
		if firstIn.Valid && lastOut.Valid && !lastOut.Time.Before(firstIn.Time) {
			status = "present"
		} else {
			status = "incomplete"
		}
	}
	var worked int32
	if firstIn.Valid && lastOut.Valid && lastOut.Time.After(firstIn.Time) {
		worked = int32(lastOut.Time.Sub(firstIn.Time).Minutes())
	}
	return worked, status
}

func mapDBErr(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return ErrConflict
		case "23503", "23514":
			return fmt.Errorf("%w: invalid reference or constraint", ErrValidation)
		}
	}
	return err
}

func toPGUUID(id *uuid.UUID) pgtype.UUID {
	if id == nil {
		return pgtype.UUID{}
	}
	return pgtype.UUID{Bytes: *id, Valid: true}
}

func fromPGUUID(id pgtype.UUID) *uuid.UUID {
	if !id.Valid {
		return nil
	}
	v := uuid.UUID(id.Bytes)
	return &v
}

func toPGTimestamptz(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: t.UTC(), Valid: true}
}

func fromPGTimestamptz(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

func toEventDTO(e db.AttendanceEvent) EventDTO {
	return EventDTO{
		ID:             e.ID,
		OrganizationID: e.OrganizationID,
		EmployeeID:     e.EmployeeID,
		EventType:      e.EventType,
		OccurredAt:     e.OccurredAt,
		AttendanceDate: e.AttendanceDate.Time.Format("2006-01-02"),
		Timezone:       e.Timezone,
		Source:         e.Source,
		CreatedAt:      e.CreatedAt,
	}
}

func toDayDTO(d db.AttendanceDay) DayDTO {
	return DayDTO{
		ID:             d.ID,
		OrganizationID: d.OrganizationID,
		EmployeeID:     d.EmployeeID,
		AttendanceDate: d.AttendanceDate.Time.Format("2006-01-02"),
		Timezone:       d.Timezone,
		FirstCheckInAt: fromPGTimestamptz(d.FirstCheckInAt),
		LastCheckOutAt: fromPGTimestamptz(d.LastCheckOutAt),
		WorkedMinutes:  d.WorkedMinutes,
		Status:         d.Status,
	}
}

func toCorrectionDTO(c db.AttendanceCorrection) CorrectionDTO {
	return CorrectionDTO{
		ID:                  c.ID,
		OrganizationID:      c.OrganizationID,
		EmployeeID:          c.EmployeeID,
		AttendanceDate:      c.AttendanceDate.Time.Format("2006-01-02"),
		RequestedCheckInAt:  fromPGTimestamptz(c.RequestedCheckInAt),
		RequestedCheckOutAt: fromPGTimestamptz(c.RequestedCheckOutAt),
		Reason:              c.Reason,
		Status:              c.Status,
		DecidedByUserID:     fromPGUUID(c.DecidedByUserID),
		DecidedAt:           fromPGTimestamptz(c.DecidedAt),
		DecisionReason:      c.DecisionReason,
		CreatedAt:           c.CreatedAt,
	}
}
