package recruitment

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

type JobPostingDTO struct {
	ID             uuid.UUID  `json:"id"`
	OrganizationID uuid.UUID  `json:"organization_id"`
	Title          string     `json:"title"`
	DepartmentID   *uuid.UUID `json:"department_id,omitempty"`
	LocationID     *uuid.UUID `json:"location_id,omitempty"`
	EmploymentType string     `json:"employment_type"`
	Status         string     `json:"status"`
	CreatedAt      time.Time  `json:"created_at"`
}

type CandidateDTO struct {
	ID              uuid.UUID  `json:"id"`
	OrganizationID  uuid.UUID  `json:"organization_id"`
	JobPostingID    uuid.UUID  `json:"job_posting_id"`
	FullName        string     `json:"full_name"`
	Email           string     `json:"email"`
	Phone           string     `json:"phone,omitempty"`
	Stage           string     `json:"stage"`
	HiredEmployeeID *uuid.UUID `json:"hired_employee_id,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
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

type CreateJobInput struct {
	Title          string
	DepartmentID   *uuid.UUID
	LocationID     *uuid.UUID
	EmploymentType string
	Status         string
}

func (s *Service) CreateJob(ctx context.Context, tc tenancy.TenantContext, in CreateJobInput) (JobPostingDTO, error) {
	if !tc.HasPermission(tenancy.PermRecruitmentManage) {
		return JobPostingDTO{}, ErrForbidden
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		return JobPostingDTO{}, fmt.Errorf("%w: title is required", ErrValidation)
	}
	if in.EmploymentType == "" {
		in.EmploymentType = "full_time"
	}
	if in.Status == "" {
		in.Status = "open"
	}

	row, err := s.queries.CreateJobPosting(ctx, db.CreateJobPostingParams{
		OrganizationID: tc.OrganizationID,
		Title:          in.Title,
		DepartmentID:   toPGUUID(in.DepartmentID),
		LocationID:     toPGUUID(in.LocationID),
		EmploymentType: in.EmploymentType,
		Status:         in.Status,
	})
	if err != nil {
		return JobPostingDTO{}, mapDBErr(err)
	}
	return toJobDTO(row), nil
}

func (s *Service) ListJobs(ctx context.Context, tc tenancy.TenantContext, status string, limit, offset int32) ([]JobPostingDTO, error) {
	if !tc.HasPermission(tenancy.PermRecruitmentRead) {
		return nil, ErrForbidden
	}
	limit, offset = clampPage(limit, offset)
	var st pgtype.Text
	if strings.TrimSpace(status) != "" {
		st = pgtype.Text{String: strings.TrimSpace(status), Valid: true}
	}
	rows, err := s.queries.ListJobPostings(ctx, db.ListJobPostingsParams{
		OrganizationID: tc.OrganizationID,
		Limit:          limit,
		Offset:         offset,
		Status:         st,
	})
	if err != nil {
		return nil, err
	}
	out := make([]JobPostingDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, toJobDTO(r))
	}
	return out, nil
}

type AddCandidateInput struct {
	JobPostingID uuid.UUID
	FullName     string
	Email        string
	Phone        string
}

func (s *Service) AddCandidate(ctx context.Context, tc tenancy.TenantContext, in AddCandidateInput) (CandidateDTO, error) {
	if !tc.HasPermission(tenancy.PermRecruitmentManage) {
		return CandidateDTO{}, ErrForbidden
	}
	in.FullName = strings.TrimSpace(in.FullName)
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	if in.FullName == "" || in.Email == "" {
		return CandidateDTO{}, fmt.Errorf("%w: full_name and email are required", ErrValidation)
	}

	row, err := s.queries.CreateCandidate(ctx, db.CreateCandidateParams{
		OrganizationID: tc.OrganizationID,
		JobPostingID:   in.JobPostingID,
		FullName:       in.FullName,
		Email:          in.Email,
		Phone:          strings.TrimSpace(in.Phone),
	})
	if err != nil {
		return CandidateDTO{}, mapDBErr(err)
	}
	return toCandidateDTO(row), nil
}

func (s *Service) UpdateStage(ctx context.Context, tc tenancy.TenantContext, candidateID uuid.UUID, stage string) (CandidateDTO, error) {
	if !tc.HasPermission(tenancy.PermRecruitmentManage) {
		return CandidateDTO{}, ErrForbidden
	}
	switch stage {
	case "applied", "screening", "interview", "offered", "rejected":
	default:
		return CandidateDTO{}, fmt.Errorf("%w: invalid stage (use /hire to mark hired)", ErrValidation)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return CandidateDTO{}, err
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	existing, err := qtx.GetCandidateForUpdate(ctx, db.GetCandidateForUpdateParams{
		OrganizationID: tc.OrganizationID,
		ID:             candidateID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CandidateDTO{}, ErrNotFound
		}
		return CandidateDTO{}, err
	}
	if existing.Stage == "hired" {
		return CandidateDTO{}, fmt.Errorf("%w: cannot change stage of hired candidate", ErrConflict)
	}

	updated, err := qtx.UpdateCandidateStage(ctx, db.UpdateCandidateStageParams{
		OrganizationID: tc.OrganizationID,
		ID:             candidateID,
		Stage:          stage,
	})
	if err != nil {
		return CandidateDTO{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return CandidateDTO{}, err
	}
	return toCandidateDTO(updated), nil
}

// Hire converts a candidate into an active employee record atomically in one transaction.
func (s *Service) Hire(ctx context.Context, tc tenancy.TenantContext, candidateID uuid.UUID, employeeNumber, workEmail, joiningDate string) (CandidateDTO, error) {
	if !tc.HasPermission(tenancy.PermRecruitmentManage) || !tc.HasPermission(tenancy.PermEmployeeWrite) {
		return CandidateDTO{}, ErrForbidden
	}
	employeeNumber = strings.TrimSpace(employeeNumber)
	workEmail = strings.ToLower(strings.TrimSpace(workEmail))
	joinDt, err := time.Parse("2006-01-02", joiningDate)
	if err != nil || employeeNumber == "" || workEmail == "" {
		return CandidateDTO{}, fmt.Errorf("%w: employee_number, work_email, and joining_date (YYYY-MM-DD) are required", ErrValidation)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return CandidateDTO{}, err
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	cand, err := qtx.GetCandidateForUpdate(ctx, db.GetCandidateForUpdateParams{
		OrganizationID: tc.OrganizationID,
		ID:             candidateID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CandidateDTO{}, ErrNotFound
		}
		return CandidateDTO{}, err
	}
	if cand.Stage == "hired" {
		return CandidateDTO{}, fmt.Errorf("%w: candidate is already hired", ErrConflict)
	}
	if cand.Stage == "rejected" {
		return CandidateDTO{}, fmt.Errorf("%w: cannot hire a rejected candidate", ErrConflict)
	}

	job, err := qtx.GetJobPostingByID(ctx, db.GetJobPostingByIDParams{
		OrganizationID: tc.OrganizationID,
		ID:             cand.JobPostingID,
	})
	if err != nil {
		return CandidateDTO{}, err
	}

	emp, err := qtx.CreateEmployee(ctx, db.CreateEmployeeParams{
		OrganizationID:   tc.OrganizationID,
		EmployeeNumber:   employeeNumber,
		FullName:         cand.FullName,
		WorkEmail:        workEmail,
		Phone:            cand.Phone,
		EmploymentStatus: "active",
		JoiningDate:      pgtype.Date{Time: joinDt, Valid: true},
		DepartmentID:     job.DepartmentID,
		LocationID:       job.LocationID,
	})
	if err != nil {
		return CandidateDTO{}, mapDBErr(err)
	}

	updated, err := qtx.UpdateCandidateStage(ctx, db.UpdateCandidateStageParams{
		OrganizationID:  tc.OrganizationID,
		ID:              candidateID,
		Stage:           "hired",
		HiredEmployeeID: pgtype.UUID{Bytes: emp.ID, Valid: true},
	})
	if err != nil {
		return CandidateDTO{}, err
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &tc.OrganizationID,
		ActorUserID:    &tc.UserID,
		Action:         "recruitment.candidate_hired",
		ResourceType:   "candidate",
		ResourceID:     candidateID.String(),
		Metadata: map[string]any{
			"employee_id": emp.ID.String(),
		},
	}); err != nil {
		return CandidateDTO{}, err
	}

	if s.outbox != nil {
		if err := s.outbox.Enqueue(ctx, qtx, &tc.OrganizationID, "recruitment.candidate_hired", "hire:"+candidateID.String(), map[string]any{
			"candidate_id": candidateID.String(),
			"employee_id":  emp.ID.String(),
		}); err != nil {
			return CandidateDTO{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return CandidateDTO{}, err
	}
	return toCandidateDTO(updated), nil
}

func (s *Service) ListCandidates(ctx context.Context, tc tenancy.TenantContext, jobID *uuid.UUID, stage string, limit, offset int32) ([]CandidateDTO, error) {
	if !tc.HasPermission(tenancy.PermRecruitmentRead) {
		return nil, ErrForbidden
	}
	limit, offset = clampPage(limit, offset)
	var st pgtype.Text
	if strings.TrimSpace(stage) != "" {
		st = pgtype.Text{String: strings.TrimSpace(stage), Valid: true}
	}
	rows, err := s.queries.ListCandidates(ctx, db.ListCandidatesParams{
		OrganizationID: tc.OrganizationID,
		Limit:          limit,
		Offset:         offset,
		JobPostingID:   toPGUUID(jobID),
		Stage:          st,
	})
	if err != nil {
		return nil, err
	}
	out := make([]CandidateDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, toCandidateDTO(r))
	}
	return out, nil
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

func toJobDTO(j db.JobPosting) JobPostingDTO {
	return JobPostingDTO{
		ID:             j.ID,
		OrganizationID: j.OrganizationID,
		Title:          j.Title,
		DepartmentID:   fromPGUUID(j.DepartmentID),
		LocationID:     fromPGUUID(j.LocationID),
		EmploymentType: j.EmploymentType,
		Status:         j.Status,
		CreatedAt:      j.CreatedAt,
	}
}

func toCandidateDTO(c db.Candidate) CandidateDTO {
	return CandidateDTO{
		ID:              c.ID,
		OrganizationID:  c.OrganizationID,
		JobPostingID:    c.JobPostingID,
		FullName:        c.FullName,
		Email:           c.Email,
		Phone:           c.Phone,
		Stage:           c.Stage,
		HiredEmployeeID: fromPGUUID(c.HiredEmployeeID),
		CreatedAt:       c.CreatedAt,
	}
}
