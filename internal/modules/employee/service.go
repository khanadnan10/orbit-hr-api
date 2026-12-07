package employee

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
	"github.com/khanadnan10/orbit-hr-api/internal/modules/tenancy"
)

var (
	ErrForbidden  = errors.New("forbidden")
	ErrValidation = errors.New("validation failed")
	ErrNotFound   = errors.New("employee not found")
	ErrConflict   = errors.New("employee conflict")
)

type EmployeeDTO struct {
	ID                 uuid.UUID  `json:"id"`
	OrganizationID     uuid.UUID  `json:"organization_id"`
	UserID             *uuid.UUID `json:"user_id,omitempty"`
	EmployeeNumber     string     `json:"employee_number"`
	FullName           string     `json:"full_name"`
	WorkEmail          string     `json:"work_email"`
	Phone              string     `json:"phone,omitempty"`
	EmploymentStatus   string     `json:"employment_status"`
	JoiningDate        string     `json:"joining_date"`
	DeactivatedAt      *time.Time `json:"deactivated_at,omitempty"`
	DepartmentID       *uuid.UUID `json:"department_id,omitempty"`
	DesignationID      *uuid.UUID `json:"designation_id,omitempty"`
	LocationID         *uuid.UUID `json:"location_id,omitempty"`
	ReportingManagerID *uuid.UUID `json:"reporting_manager_id,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

type ChangeHistoryDTO struct {
	ID              uuid.UUID  `json:"id"`
	EmployeeID      uuid.UUID  `json:"employee_id"`
	ChangedByUserID *uuid.UUID `json:"changed_by_user_id,omitempty"`
	FieldName       string     `json:"field_name"`
	PreviousValue   string     `json:"previous_value"`
	NewValue        string     `json:"new_value"`
	Reason          string     `json:"reason,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
}

type Service struct {
	pool    *pgxpool.Pool
	queries *db.Queries
	audit   *audit.Recorder
}

func NewService(pool *pgxpool.Pool, auditRecorder *audit.Recorder) *Service {
	return &Service{
		pool:    pool,
		queries: db.New(pool),
		audit:   auditRecorder,
	}
}

type CreateInput struct {
	UserID             *uuid.UUID
	EmployeeNumber     string
	FullName           string
	WorkEmail          string
	Phone              string
	JoiningDate        string // YYYY-MM-DD
	DepartmentID       *uuid.UUID
	DesignationID      *uuid.UUID
	LocationID         *uuid.UUID
	ReportingManagerID *uuid.UUID
}

func (s *Service) Create(ctx context.Context, tc tenancy.TenantContext, in CreateInput) (EmployeeDTO, error) {
	if !tc.HasPermission(tenancy.PermEmployeeWrite) {
		return EmployeeDTO{}, ErrForbidden
	}

	in.EmployeeNumber = strings.TrimSpace(in.EmployeeNumber)
	in.FullName = strings.TrimSpace(in.FullName)
	in.WorkEmail = strings.ToLower(strings.TrimSpace(in.WorkEmail))
	in.Phone = strings.TrimSpace(in.Phone)

	if in.EmployeeNumber == "" || in.FullName == "" || in.WorkEmail == "" || in.JoiningDate == "" {
		return EmployeeDTO{}, fmt.Errorf("%w: employee_number, full_name, work_email, and joining_date are required", ErrValidation)
	}
	joinDate, err := time.Parse("2006-01-02", in.JoiningDate)
	if err != nil {
		return EmployeeDTO{}, fmt.Errorf("%w: joining_date must be YYYY-MM-DD", ErrValidation)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return EmployeeDTO{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)

	if in.ReportingManagerID != nil {
		if err := validateManagerSameTenant(ctx, qtx, tc.OrganizationID, uuid.Nil, *in.ReportingManagerID); err != nil {
			return EmployeeDTO{}, err
		}
	}

	row, err := qtx.CreateEmployee(ctx, db.CreateEmployeeParams{
		OrganizationID:     tc.OrganizationID,
		UserID:             toPGUUID(in.UserID),
		EmployeeNumber:     in.EmployeeNumber,
		FullName:           in.FullName,
		WorkEmail:          in.WorkEmail,
		Phone:              in.Phone,
		EmploymentStatus:   "active",
		JoiningDate:        pgtype.Date{Time: joinDate, Valid: true},
		DepartmentID:       toPGUUID(in.DepartmentID),
		DesignationID:      toPGUUID(in.DesignationID),
		LocationID:         toPGUUID(in.LocationID),
		ReportingManagerID: toPGUUID(in.ReportingManagerID),
	})
	if err != nil {
		return EmployeeDTO{}, mapDBErr(err)
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &tc.OrganizationID,
		ActorUserID:    &tc.UserID,
		Action:         "employee.created",
		ResourceType:   "employee",
		ResourceID:     row.ID.String(),
		Metadata: map[string]any{
			"employee_number": row.EmployeeNumber,
		},
	}); err != nil {
		return EmployeeDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return EmployeeDTO{}, fmt.Errorf("commit tx: %w", err)
	}
	return toDTO(row), nil
}

func (s *Service) GetByID(ctx context.Context, tc tenancy.TenantContext, employeeID uuid.UUID) (EmployeeDTO, error) {
	if !tc.HasPermission(tenancy.PermEmployeeRead) {
		return EmployeeDTO{}, ErrForbidden
	}

	row, err := s.queries.GetEmployeeByID(ctx, db.GetEmployeeByIDParams{
		OrganizationID: tc.OrganizationID,
		ID:             employeeID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return EmployeeDTO{}, ErrNotFound
		}
		return EmployeeDTO{}, fmt.Errorf("get employee: %w", err)
	}
	return toDTO(row), nil
}

// GetMyProfile returns the employee record linked to the authenticated user in tc.OrganizationID.
func (s *Service) GetMyProfile(ctx context.Context, tc tenancy.TenantContext) (EmployeeDTO, error) {
	row, err := s.queries.GetEmployeeByUserID(ctx, db.GetEmployeeByUserIDParams{
		OrganizationID: tc.OrganizationID,
		UserID:         pgtype.UUID{Bytes: tc.UserID, Valid: true},
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return EmployeeDTO{}, ErrNotFound
		}
		return EmployeeDTO{}, fmt.Errorf("get my employee profile: %w", err)
	}
	return toDTO(row), nil
}

type ListFilter struct {
	Query         string
	Status        string
	DepartmentID  *uuid.UUID
	DesignationID *uuid.UUID
	LocationID    *uuid.UUID
	Limit         int32
	Offset        int32
}

func (s *Service) List(ctx context.Context, tc tenancy.TenantContext, f ListFilter) ([]EmployeeDTO, error) {
	if !tc.HasPermission(tenancy.PermEmployeeRead) {
		return nil, ErrForbidden
	}
	if f.Limit <= 0 || f.Limit > 100 {
		f.Limit = 20
	}
	if f.Offset < 0 {
		f.Offset = 0
	}

	var status pgtype.Text
	if strings.TrimSpace(f.Status) != "" {
		status = pgtype.Text{String: strings.TrimSpace(f.Status), Valid: true}
	}
	var query pgtype.Text
	if strings.TrimSpace(f.Query) != "" {
		query = pgtype.Text{String: strings.TrimSpace(f.Query), Valid: true}
	}

	rows, err := s.queries.ListEmployees(ctx, db.ListEmployeesParams{
		OrganizationID: tc.OrganizationID,
		Limit:          f.Limit,
		Offset:         f.Offset,
		Status:         status,
		DepartmentID:   toPGUUID(f.DepartmentID),
		DesignationID:  toPGUUID(f.DesignationID),
		LocationID:     toPGUUID(f.LocationID),
		Query:          query,
	})
	if err != nil {
		return nil, fmt.Errorf("list employees: %w", err)
	}

	out := make([]EmployeeDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, toDTO(r))
	}
	return out, nil
}

// ExportEmployees returns a bounded, tenant-scoped list of employees for CSV export and records an audit entry.
func (s *Service) ExportEmployees(ctx context.Context, tc tenancy.TenantContext) ([]EmployeeDTO, error) {
	if !tc.HasPermission(tenancy.PermEmployeeRead) {
		return nil, ErrForbidden
	}

	rows, err := s.queries.ListEmployees(ctx, db.ListEmployeesParams{
		OrganizationID: tc.OrganizationID,
		Limit:          1000,
		Offset:         0,
	})
	if err != nil {
		return nil, fmt.Errorf("export employees: %w", err)
	}

	_ = s.audit.Record(ctx, s.queries, audit.Entry{
		OrganizationID: &tc.OrganizationID,
		ActorUserID:    &tc.UserID,
		Action:         "employee.exported",
		ResourceType:   "employee",
		ResourceID:     tc.OrganizationID.String(),
		Metadata: map[string]any{
			"count": len(rows),
		},
	})

	out := make([]EmployeeDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, toDTO(r))
	}
	return out, nil
}

// SanitizeCSVCell prevents spreadsheet formula injection (=, +, -, @, tab, CR).
func SanitizeCSVCell(v string) string {
	if v == "" {
		return ""
	}
	switch v[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + v
	default:
		return v
	}
}

type UpdateInput struct {
	FullName           *string
	WorkEmail          *string
	Phone              *string
	DepartmentID       *uuid.UUID
	ClearDepartment    bool
	DesignationID      *uuid.UUID
	ClearDesignation   bool
	LocationID         *uuid.UUID
	ClearLocation      bool
	ReportingManagerID *uuid.UUID
	ClearManager       bool
	Reason             string
}

func (s *Service) Update(ctx context.Context, tc tenancy.TenantContext, employeeID uuid.UUID, in UpdateInput) (EmployeeDTO, error) {
	if !tc.HasPermission(tenancy.PermEmployeeWrite) {
		return EmployeeDTO{}, ErrForbidden
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return EmployeeDTO{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	existing, err := qtx.GetEmployeeByIDForUpdate(ctx, db.GetEmployeeByIDForUpdateParams{
		OrganizationID: tc.OrganizationID,
		ID:             employeeID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return EmployeeDTO{}, ErrNotFound
		}
		return EmployeeDTO{}, fmt.Errorf("lock employee: %w", err)
	}

	fullName := existing.FullName
	if in.FullName != nil {
		trimmed := strings.TrimSpace(*in.FullName)
		if trimmed == "" {
			return EmployeeDTO{}, fmt.Errorf("%w: full_name cannot be empty", ErrValidation)
		}
		fullName = trimmed
	}

	workEmail := existing.WorkEmail
	if in.WorkEmail != nil {
		trimmed := strings.ToLower(strings.TrimSpace(*in.WorkEmail))
		if trimmed == "" {
			return EmployeeDTO{}, fmt.Errorf("%w: work_email cannot be empty", ErrValidation)
		}
		workEmail = trimmed
	}

	phone := existing.Phone
	if in.Phone != nil {
		phone = strings.TrimSpace(*in.Phone)
	}

	deptID := existing.DepartmentID
	if in.ClearDepartment {
		deptID = pgtype.UUID{}
	} else if in.DepartmentID != nil {
		deptID = toPGUUID(in.DepartmentID)
	}

	desigID := existing.DesignationID
	if in.ClearDesignation {
		desigID = pgtype.UUID{}
	} else if in.DesignationID != nil {
		desigID = toPGUUID(in.DesignationID)
	}

	locID := existing.LocationID
	if in.ClearLocation {
		locID = pgtype.UUID{}
	} else if in.LocationID != nil {
		locID = toPGUUID(in.LocationID)
	}

	mgrID := existing.ReportingManagerID
	if in.ClearManager {
		mgrID = pgtype.UUID{}
	} else if in.ReportingManagerID != nil {
		if err := validateManagerSameTenant(ctx, qtx, tc.OrganizationID, employeeID, *in.ReportingManagerID); err != nil {
			return EmployeeDTO{}, err
		}
		mgrID = toPGUUID(in.ReportingManagerID)
	}

	updated, err := qtx.UpdateEmployee(ctx, db.UpdateEmployeeParams{
		OrganizationID:     tc.OrganizationID,
		ID:                 employeeID,
		FullName:           fullName,
		WorkEmail:          workEmail,
		Phone:              phone,
		DepartmentID:       deptID,
		DesignationID:      desigID,
		LocationID:         locID,
		ReportingManagerID: mgrID,
	})
	if err != nil {
		return EmployeeDTO{}, mapDBErr(err)
	}

	// Record history for key employment structure changes
	changedFields := make([]string, 0, 4)
	if err := recordFieldChange(ctx, qtx, tc, employeeID, "department_id", uuidStr(existing.DepartmentID), uuidStr(updated.DepartmentID), in.Reason, &changedFields); err != nil {
		return EmployeeDTO{}, err
	}
	if err := recordFieldChange(ctx, qtx, tc, employeeID, "designation_id", uuidStr(existing.DesignationID), uuidStr(updated.DesignationID), in.Reason, &changedFields); err != nil {
		return EmployeeDTO{}, err
	}
	if err := recordFieldChange(ctx, qtx, tc, employeeID, "location_id", uuidStr(existing.LocationID), uuidStr(updated.LocationID), in.Reason, &changedFields); err != nil {
		return EmployeeDTO{}, err
	}
	if err := recordFieldChange(ctx, qtx, tc, employeeID, "reporting_manager_id", uuidStr(existing.ReportingManagerID), uuidStr(updated.ReportingManagerID), in.Reason, &changedFields); err != nil {
		return EmployeeDTO{}, err
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &tc.OrganizationID,
		ActorUserID:    &tc.UserID,
		Action:         "employee.updated",
		ResourceType:   "employee",
		ResourceID:     employeeID.String(),
		Metadata: map[string]any{
			"changed_fields": changedFields,
		},
	}); err != nil {
		return EmployeeDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return EmployeeDTO{}, fmt.Errorf("commit tx: %w", err)
	}
	return toDTO(updated), nil
}

func (s *Service) Deactivate(ctx context.Context, tc tenancy.TenantContext, employeeID uuid.UUID, reason string) (EmployeeDTO, error) {
	if !tc.HasPermission(tenancy.PermEmployeeWrite) {
		return EmployeeDTO{}, ErrForbidden
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return EmployeeDTO{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	existing, err := qtx.GetEmployeeByIDForUpdate(ctx, db.GetEmployeeByIDForUpdateParams{
		OrganizationID: tc.OrganizationID,
		ID:             employeeID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return EmployeeDTO{}, ErrNotFound
		}
		return EmployeeDTO{}, fmt.Errorf("lock employee: %w", err)
	}

	updated, err := qtx.DeactivateEmployee(ctx, db.DeactivateEmployeeParams{
		OrganizationID: tc.OrganizationID,
		ID:             employeeID,
	})
	if err != nil {
		return EmployeeDTO{}, fmt.Errorf("deactivate employee: %w", err)
	}

	if existing.EmploymentStatus != "deactivated" {
		if _, err := qtx.CreateEmployeeChangeHistory(ctx, db.CreateEmployeeChangeHistoryParams{
			OrganizationID:  tc.OrganizationID,
			EmployeeID:      employeeID,
			ChangedByUserID: pgtype.UUID{Bytes: tc.UserID, Valid: true},
			FieldName:       "employment_status",
			PreviousValue:   existing.EmploymentStatus,
			NewValue:        "deactivated",
			Reason:          strings.TrimSpace(reason),
		}); err != nil {
			return EmployeeDTO{}, fmt.Errorf("record change history: %w", err)
		}
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &tc.OrganizationID,
		ActorUserID:    &tc.UserID,
		Action:         "employee.deactivated",
		ResourceType:   "employee",
		ResourceID:     employeeID.String(),
	}); err != nil {
		return EmployeeDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return EmployeeDTO{}, fmt.Errorf("commit tx: %w", err)
	}
	return toDTO(updated), nil
}

func (s *Service) ListChangeHistory(ctx context.Context, tc tenancy.TenantContext, employeeID uuid.UUID, limit, offset int32) ([]ChangeHistoryDTO, error) {
	if !tc.HasPermission(tenancy.PermEmployeeRead) {
		return nil, ErrForbidden
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}

	rows, err := s.queries.ListEmployeeChangeHistory(ctx, db.ListEmployeeChangeHistoryParams{
		OrganizationID: tc.OrganizationID,
		EmployeeID:     employeeID,
		Limit:          limit,
		Offset:         offset,
	})
	if err != nil {
		return nil, fmt.Errorf("list employee history: %w", err)
	}

	out := make([]ChangeHistoryDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, ChangeHistoryDTO{
			ID:              r.ID,
			EmployeeID:      r.EmployeeID,
			ChangedByUserID: fromPGUUID(r.ChangedByUserID),
			FieldName:       r.FieldName,
			PreviousValue:   r.PreviousValue,
			NewValue:        r.NewValue,
			Reason:          r.Reason,
			CreatedAt:       r.CreatedAt,
		})
	}
	return out, nil
}

// validateManagerSameTenant ensures managerID belongs to orgID and does not create a cycle.
func validateManagerSameTenant(ctx context.Context, q db.Querier, orgID, employeeID, managerID uuid.UUID) error {
	if employeeID != uuid.Nil && employeeID == managerID {
		return fmt.Errorf("%w: employee cannot report to themselves", ErrValidation)
	}

	curr := managerID
	visited := make(map[uuid.UUID]struct{}, 8)
	for depth := 0; depth < 50; depth++ {
		if _, seen := visited[curr]; seen {
			return fmt.Errorf("%w: reporting hierarchy cycle detected", ErrValidation)
		}
		visited[curr] = struct{}{}

		nextMgr, err := q.GetEmployeeManagerID(ctx, db.GetEmployeeManagerIDParams{
			OrganizationID: orgID,
			ID:             curr,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("%w: reporting_manager_id not found in organization", ErrValidation)
			}
			return fmt.Errorf("lookup reporting manager: %w", err)
		}

		if !nextMgr.Valid {
			return nil
		}
		nextID := uuid.UUID(nextMgr.Bytes)
		if employeeID != uuid.Nil && nextID == employeeID {
			return fmt.Errorf("%w: reporting hierarchy cycle detected", ErrValidation)
		}
		curr = nextID
	}
	return fmt.Errorf("%w: reporting hierarchy depth limit exceeded", ErrValidation)
}

func recordFieldChange(ctx context.Context, q db.Querier, tc tenancy.TenantContext, empID uuid.UUID, field, prev, next, reason string, changed *[]string) error {
	if prev == next {
		return nil
	}
	*changed = append(*changed, field)
	_, err := q.CreateEmployeeChangeHistory(ctx, db.CreateEmployeeChangeHistoryParams{
		OrganizationID:  tc.OrganizationID,
		EmployeeID:      empID,
		ChangedByUserID: pgtype.UUID{Bytes: tc.UserID, Valid: true},
		FieldName:       field,
		PreviousValue:   prev,
		NewValue:        next,
		Reason:          strings.TrimSpace(reason),
	})
	if err != nil {
		return fmt.Errorf("record %s history: %w", field, err)
	}
	return nil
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

func uuidStr(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	return uuid.UUID(id.Bytes).String()
}

func toDTO(e db.Employee) EmployeeDTO {
	var deact *time.Time
	if e.DeactivatedAt.Valid {
		t := e.DeactivatedAt.Time
		deact = &t
	}
	var joinDate string
	if e.JoiningDate.Valid {
		joinDate = e.JoiningDate.Time.Format("2006-01-02")
	}
	return EmployeeDTO{
		ID:                 e.ID,
		OrganizationID:     e.OrganizationID,
		UserID:             fromPGUUID(e.UserID),
		EmployeeNumber:     e.EmployeeNumber,
		FullName:           e.FullName,
		WorkEmail:          e.WorkEmail,
		Phone:              e.Phone,
		EmploymentStatus:   e.EmploymentStatus,
		JoiningDate:        joinDate,
		DeactivatedAt:      deact,
		DepartmentID:       fromPGUUID(e.DepartmentID),
		DesignationID:      fromPGUUID(e.DesignationID),
		LocationID:         fromPGUUID(e.LocationID),
		ReportingManagerID: fromPGUUID(e.ReportingManagerID),
		CreatedAt:          e.CreatedAt,
		UpdatedAt:          e.UpdatedAt,
	}
}
