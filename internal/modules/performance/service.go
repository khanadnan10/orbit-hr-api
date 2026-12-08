package performance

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

type ReviewCycleDTO struct {
	ID             uuid.UUID `json:"id"`
	OrganizationID uuid.UUID `json:"organization_id"`
	Name           string    `json:"name"`
	StartDate      string    `json:"start_date"`
	EndDate        string    `json:"end_date"`
	Status         string    `json:"status"`
}

type GoalDTO struct {
	ID              uuid.UUID `json:"id"`
	OrganizationID  uuid.UUID `json:"organization_id"`
	ReviewCycleID   uuid.UUID `json:"review_cycle_id"`
	EmployeeID      uuid.UUID `json:"employee_id"`
	Title           string    `json:"title"`
	Description     string    `json:"description,omitempty"`
	WeightPercent   int32     `json:"weight_percent"`
	ProgressPercent int32     `json:"progress_percent"`
	Status          string    `json:"status"`
}

type ReviewDTO struct {
	ID                 uuid.UUID  `json:"id"`
	OrganizationID     uuid.UUID  `json:"organization_id"`
	ReviewCycleID      uuid.UUID  `json:"review_cycle_id"`
	EmployeeID         uuid.UUID  `json:"employee_id"`
	SelfRating         *int32     `json:"self_rating,omitempty"`
	SelfComment        string     `json:"self_comment,omitempty"`
	SelfSubmittedAt    *time.Time `json:"self_submitted_at,omitempty"`
	ManagerRating      *int32     `json:"manager_rating,omitempty"`
	ManagerComment     string     `json:"manager_comment,omitempty"`
	ReviewedByUserID   *uuid.UUID `json:"reviewed_by_user_id,omitempty"`
	ManagerSubmittedAt *time.Time `json:"manager_submitted_at,omitempty"`
	Status             string     `json:"status"`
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

func (s *Service) CreateCycle(ctx context.Context, tc tenancy.TenantContext, name, startDate, endDate, status string) (ReviewCycleDTO, error) {
	if !tc.HasPermission(tenancy.PermPerformanceManage) {
		return ReviewCycleDTO{}, ErrForbidden
	}
	name = strings.TrimSpace(name)
	start, err := time.Parse("2006-01-02", startDate)
	if err != nil {
		return ReviewCycleDTO{}, fmt.Errorf("%w: start_date must be YYYY-MM-DD", ErrValidation)
	}
	end, err := time.Parse("2006-01-02", endDate)
	if err != nil {
		return ReviewCycleDTO{}, fmt.Errorf("%w: end_date must be YYYY-MM-DD", ErrValidation)
	}
	if name == "" || end.Before(start) {
		return ReviewCycleDTO{}, fmt.Errorf("%w: name and valid date range are required", ErrValidation)
	}
	if status == "" {
		status = "active"
	}
	switch status {
	case "draft", "active", "closed":
	default:
		return ReviewCycleDTO{}, fmt.Errorf("%w: invalid status", ErrValidation)
	}

	row, err := s.queries.CreateReviewCycle(ctx, db.CreateReviewCycleParams{
		OrganizationID: tc.OrganizationID,
		Name:           name,
		StartDate:      pgtype.Date{Time: start, Valid: true},
		EndDate:        pgtype.Date{Time: end, Valid: true},
		Status:         status,
	})
	if err != nil {
		return ReviewCycleDTO{}, mapDBErr(err)
	}
	return toCycleDTO(row), nil
}

func (s *Service) ListCycles(ctx context.Context, tc tenancy.TenantContext, limit, offset int32) ([]ReviewCycleDTO, error) {
	if !tc.HasPermission(tenancy.PermPerformanceRead) {
		return nil, ErrForbidden
	}
	limit, offset = clampPage(limit, offset)
	rows, err := s.queries.ListReviewCycles(ctx, db.ListReviewCyclesParams{
		OrganizationID: tc.OrganizationID,
		Limit:          limit,
		Offset:         offset,
	})
	if err != nil {
		return nil, err
	}
	out := make([]ReviewCycleDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, toCycleDTO(r))
	}
	return out, nil
}

type CreateGoalInput struct {
	ReviewCycleID uuid.UUID
	EmployeeID    uuid.UUID
	Title         string
	Description   string
	WeightPercent int32
}

func (s *Service) CreateGoal(ctx context.Context, tc tenancy.TenantContext, in CreateGoalInput) (GoalDTO, error) {
	if !tc.HasPermission(tenancy.PermPerformanceWrite) {
		return GoalDTO{}, ErrForbidden
	}
	if err := s.requireSelfOrPrivileged(ctx, tc, in.EmployeeID); err != nil {
		return GoalDTO{}, err
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.WeightPercent == 0 {
		in.WeightPercent = 100
	}
	if in.Title == "" || in.WeightPercent < 1 || in.WeightPercent > 100 {
		return GoalDTO{}, fmt.Errorf("%w: title and weight_percent (1..100) are required", ErrValidation)
	}

	row, err := s.queries.CreatePerformanceGoal(ctx, db.CreatePerformanceGoalParams{
		OrganizationID: tc.OrganizationID,
		ReviewCycleID:  in.ReviewCycleID,
		EmployeeID:     in.EmployeeID,
		Title:          in.Title,
		Description:    strings.TrimSpace(in.Description),
		WeightPercent:  in.WeightPercent,
	})
	if err != nil {
		return GoalDTO{}, mapDBErr(err)
	}
	return toGoalDTO(row), nil
}

func (s *Service) UpdateGoalProgress(ctx context.Context, tc tenancy.TenantContext, goalID uuid.UUID, progress int32, status string) (GoalDTO, error) {
	if !tc.HasPermission(tenancy.PermPerformanceWrite) {
		return GoalDTO{}, ErrForbidden
	}
	if progress < 0 || progress > 100 {
		return GoalDTO{}, fmt.Errorf("%w: progress_percent must be 0..100", ErrValidation)
	}
	switch status {
	case "in_progress", "completed", "cancelled":
	default:
		return GoalDTO{}, fmt.Errorf("%w: invalid goal status", ErrValidation)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return GoalDTO{}, err
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	existing, err := qtx.GetPerformanceGoalForUpdate(ctx, db.GetPerformanceGoalForUpdateParams{
		OrganizationID: tc.OrganizationID,
		ID:             goalID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return GoalDTO{}, ErrNotFound
		}
		return GoalDTO{}, err
	}
	if err := s.requireSelfOrPrivileged(ctx, tc, existing.EmployeeID); err != nil {
		return GoalDTO{}, err
	}

	updated, err := qtx.UpdatePerformanceGoalProgress(ctx, db.UpdatePerformanceGoalProgressParams{
		OrganizationID:  tc.OrganizationID,
		ID:              goalID,
		ProgressPercent: progress,
		Status:          status,
	})
	if err != nil {
		return GoalDTO{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return GoalDTO{}, err
	}
	return toGoalDTO(updated), nil
}

func (s *Service) ListGoals(ctx context.Context, tc tenancy.TenantContext, empID, cycleID *uuid.UUID, limit, offset int32) ([]GoalDTO, error) {
	if !tc.HasPermission(tenancy.PermPerformanceRead) {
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
	limit, offset = clampPage(limit, offset)
	rows, err := s.queries.ListPerformanceGoals(ctx, db.ListPerformanceGoalsParams{
		OrganizationID: tc.OrganizationID,
		Limit:          limit,
		Offset:         offset,
		EmployeeID:     toPGUUID(empID),
		ReviewCycleID:  toPGUUID(cycleID),
	})
	if err != nil {
		return nil, err
	}
	out := make([]GoalDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, toGoalDTO(r))
	}
	return out, nil
}

func (s *Service) SubmitSelfReview(ctx context.Context, tc tenancy.TenantContext, cycleID, empID uuid.UUID, rating int32, comment string) (ReviewDTO, error) {
	if !tc.HasPermission(tenancy.PermPerformanceWrite) {
		return ReviewDTO{}, ErrForbidden
	}
	if err := s.requireSelfOrPrivileged(ctx, tc, empID); err != nil {
		return ReviewDTO{}, err
	}
	if rating < 1 || rating > 5 {
		return ReviewDTO{}, fmt.Errorf("%w: self_rating must be 1..5", ErrValidation)
	}

	row, err := s.queries.UpsertSelfPerformanceReview(ctx, db.UpsertSelfPerformanceReviewParams{
		OrganizationID: tc.OrganizationID,
		ReviewCycleID:  cycleID,
		EmployeeID:     empID,
		SelfRating:     pgtype.Int4{Int32: rating, Valid: true},
		SelfComment:    strings.TrimSpace(comment),
	})
	if err != nil {
		return ReviewDTO{}, mapDBErr(err)
	}
	return toReviewDTO(row), nil
}

func (s *Service) SubmitManagerReview(ctx context.Context, tc tenancy.TenantContext, cycleID, empID uuid.UUID, rating int32, comment string) (ReviewDTO, error) {
	if tc.Role == tenancy.RoleEmployee {
		return ReviewDTO{}, ErrForbidden
	}
	if !tc.HasPermission(tenancy.PermPerformanceWrite) {
		return ReviewDTO{}, ErrForbidden
	}
	if rating < 1 || rating > 5 {
		return ReviewDTO{}, fmt.Errorf("%w: manager_rating must be 1..5", ErrValidation)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ReviewDTO{}, err
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	row, err := qtx.UpsertManagerPerformanceReview(ctx, db.UpsertManagerPerformanceReviewParams{
		OrganizationID:   tc.OrganizationID,
		ReviewCycleID:    cycleID,
		EmployeeID:       empID,
		ManagerRating:    pgtype.Int4{Int32: rating, Valid: true},
		ManagerComment:   strings.TrimSpace(comment),
		ReviewedByUserID: pgtype.UUID{Bytes: tc.UserID, Valid: true},
	})
	if err != nil {
		return ReviewDTO{}, mapDBErr(err)
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &tc.OrganizationID,
		ActorUserID:    &tc.UserID,
		Action:         "performance_review.completed",
		ResourceType:   "performance_review",
		ResourceID:     row.ID.String(),
		Metadata: map[string]any{
			"employee_id": empID.String(),
		},
	}); err != nil {
		return ReviewDTO{}, err
	}

	if s.outbox != nil {
		if err := s.outbox.Enqueue(ctx, qtx, &tc.OrganizationID, "performance.review_completed", "perf_rev:"+row.ID.String(), map[string]any{
			"review_id":   row.ID.String(),
			"employee_id": empID.String(),
		}); err != nil {
			return ReviewDTO{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return ReviewDTO{}, err
	}
	return toReviewDTO(row), nil
}

func (s *Service) ListReviews(ctx context.Context, tc tenancy.TenantContext, empID, cycleID *uuid.UUID, limit, offset int32) ([]ReviewDTO, error) {
	if !tc.HasPermission(tenancy.PermPerformanceRead) {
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
	limit, offset = clampPage(limit, offset)
	rows, err := s.queries.ListPerformanceReviews(ctx, db.ListPerformanceReviewsParams{
		OrganizationID: tc.OrganizationID,
		Limit:          limit,
		Offset:         offset,
		EmployeeID:     toPGUUID(empID),
		ReviewCycleID:  toPGUUID(cycleID),
	})
	if err != nil {
		return nil, err
	}
	out := make([]ReviewDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, toReviewDTO(r))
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

func clampPage(limit, offset int32) (int32, int32) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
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

func fromPGTimestamptz(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

func fromPGInt4(i pgtype.Int4) *int32 {
	if !i.Valid {
		return nil
	}
	v := i.Int32
	return &v
}

func toCycleDTO(c db.ReviewCycle) ReviewCycleDTO {
	return ReviewCycleDTO{
		ID:             c.ID,
		OrganizationID: c.OrganizationID,
		Name:           c.Name,
		StartDate:      c.StartDate.Time.Format("2006-01-02"),
		EndDate:        c.EndDate.Time.Format("2006-01-02"),
		Status:         c.Status,
	}
}

func toGoalDTO(g db.PerformanceGoal) GoalDTO {
	return GoalDTO{
		ID:              g.ID,
		OrganizationID:  g.OrganizationID,
		ReviewCycleID:   g.ReviewCycleID,
		EmployeeID:      g.EmployeeID,
		Title:           g.Title,
		Description:     g.Description,
		WeightPercent:   g.WeightPercent,
		ProgressPercent: g.ProgressPercent,
		Status:          g.Status,
	}
}

func toReviewDTO(r db.PerformanceReview) ReviewDTO {
	return ReviewDTO{
		ID:                 r.ID,
		OrganizationID:     r.OrganizationID,
		ReviewCycleID:      r.ReviewCycleID,
		EmployeeID:         r.EmployeeID,
		SelfRating:         fromPGInt4(r.SelfRating),
		SelfComment:        r.SelfComment,
		SelfSubmittedAt:    fromPGTimestamptz(r.SelfSubmittedAt),
		ManagerRating:      fromPGInt4(r.ManagerRating),
		ManagerComment:     r.ManagerComment,
		ReviewedByUserID:   fromPGUUID(r.ReviewedByUserID),
		ManagerSubmittedAt: fromPGTimestamptz(r.ManagerSubmittedAt),
		Status:             r.Status,
	}
}
