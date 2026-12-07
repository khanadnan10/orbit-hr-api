package organization

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/khanadnan10/orbit-hr-api/generated/db"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/audit"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/tenancy"
)

var (
	ErrForbidden  = errors.New("forbidden")
	ErrValidation = errors.New("validation failed")
	ErrConflict   = errors.New("resource already exists")
)

type DepartmentDTO struct {
	ID             uuid.UUID `json:"id"`
	OrganizationID uuid.UUID `json:"organization_id"`
	Name           string    `json:"name"`
	Code           string    `json:"code"`
	IsActive       bool      `json:"is_active"`
	CreatedAt      time.Time `json:"created_at"`
}

type DesignationDTO struct {
	ID             uuid.UUID `json:"id"`
	OrganizationID uuid.UUID `json:"organization_id"`
	Name           string    `json:"name"`
	Level          int32     `json:"level"`
	IsActive       bool      `json:"is_active"`
	CreatedAt      time.Time `json:"created_at"`
}

type LocationDTO struct {
	ID             uuid.UUID `json:"id"`
	OrganizationID uuid.UUID `json:"organization_id"`
	Name           string    `json:"name"`
	City           string    `json:"city"`
	State          string    `json:"state"`
	Country        string    `json:"country"`
	Timezone       string    `json:"timezone"`
	IsActive       bool      `json:"is_active"`
	CreatedAt      time.Time `json:"created_at"`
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

func (s *Service) CreateDepartment(ctx context.Context, tc tenancy.TenantContext, name, code string) (DepartmentDTO, error) {
	if !tc.HasPermission(tenancy.PermEmployeeWrite) {
		return DepartmentDTO{}, ErrForbidden
	}
	name = strings.TrimSpace(name)
	code = strings.TrimSpace(code)
	if name == "" {
		return DepartmentDTO{}, fmt.Errorf("%w: department name is required", ErrValidation)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return DepartmentDTO{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	row, err := qtx.CreateDepartment(ctx, db.CreateDepartmentParams{
		OrganizationID: tc.OrganizationID,
		Name:           name,
		Code:           code,
	})
	if err != nil {
		return DepartmentDTO{}, mapDBErr(err)
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &tc.OrganizationID,
		ActorUserID:    &tc.UserID,
		Action:         "department.created",
		ResourceType:   "department",
		ResourceID:     row.ID.String(),
		Metadata:       map[string]any{"name": row.Name},
	}); err != nil {
		return DepartmentDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return DepartmentDTO{}, fmt.Errorf("commit tx: %w", err)
	}
	return DepartmentDTO{
		ID:             row.ID,
		OrganizationID: row.OrganizationID,
		Name:           row.Name,
		Code:           row.Code,
		IsActive:       row.IsActive,
		CreatedAt:      row.CreatedAt,
	}, nil
}

func (s *Service) ListDepartments(ctx context.Context, tc tenancy.TenantContext, limit, offset int32) ([]DepartmentDTO, error) {
	if !tc.HasPermission(tenancy.PermOrgRead) {
		return nil, ErrForbidden
	}
	limit, offset = clampPage(limit, offset)

	rows, err := s.queries.ListDepartments(ctx, db.ListDepartmentsParams{
		OrganizationID: tc.OrganizationID,
		Limit:          limit,
		Offset:         offset,
	})
	if err != nil {
		return nil, fmt.Errorf("list departments: %w", err)
	}
	out := make([]DepartmentDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, DepartmentDTO{
			ID:             r.ID,
			OrganizationID: r.OrganizationID,
			Name:           r.Name,
			Code:           r.Code,
			IsActive:       r.IsActive,
			CreatedAt:      r.CreatedAt,
		})
	}
	return out, nil
}

func (s *Service) CreateDesignation(ctx context.Context, tc tenancy.TenantContext, name string, level int32) (DesignationDTO, error) {
	if !tc.HasPermission(tenancy.PermEmployeeWrite) {
		return DesignationDTO{}, ErrForbidden
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return DesignationDTO{}, fmt.Errorf("%w: designation name is required", ErrValidation)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return DesignationDTO{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	row, err := qtx.CreateDesignation(ctx, db.CreateDesignationParams{
		OrganizationID: tc.OrganizationID,
		Name:           name,
		Level:          level,
	})
	if err != nil {
		return DesignationDTO{}, mapDBErr(err)
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &tc.OrganizationID,
		ActorUserID:    &tc.UserID,
		Action:         "designation.created",
		ResourceType:   "designation",
		ResourceID:     row.ID.String(),
		Metadata:       map[string]any{"name": row.Name},
	}); err != nil {
		return DesignationDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return DesignationDTO{}, fmt.Errorf("commit tx: %w", err)
	}
	return DesignationDTO{
		ID:             row.ID,
		OrganizationID: row.OrganizationID,
		Name:           row.Name,
		Level:          row.Level,
		IsActive:       row.IsActive,
		CreatedAt:      row.CreatedAt,
	}, nil
}

func (s *Service) ListDesignations(ctx context.Context, tc tenancy.TenantContext, limit, offset int32) ([]DesignationDTO, error) {
	if !tc.HasPermission(tenancy.PermOrgRead) {
		return nil, ErrForbidden
	}
	limit, offset = clampPage(limit, offset)

	rows, err := s.queries.ListDesignations(ctx, db.ListDesignationsParams{
		OrganizationID: tc.OrganizationID,
		Limit:          limit,
		Offset:         offset,
	})
	if err != nil {
		return nil, fmt.Errorf("list designations: %w", err)
	}
	out := make([]DesignationDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, DesignationDTO{
			ID:             r.ID,
			OrganizationID: r.OrganizationID,
			Name:           r.Name,
			Level:          r.Level,
			IsActive:       r.IsActive,
			CreatedAt:      r.CreatedAt,
		})
	}
	return out, nil
}

type CreateLocationInput struct {
	Name     string
	City     string
	State    string
	Country  string
	Timezone string
}

func (s *Service) CreateLocation(ctx context.Context, tc tenancy.TenantContext, in CreateLocationInput) (LocationDTO, error) {
	if !tc.HasPermission(tenancy.PermEmployeeWrite) {
		return LocationDTO{}, ErrForbidden
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return LocationDTO{}, fmt.Errorf("%w: location name is required", ErrValidation)
	}
	if in.Country == "" {
		in.Country = "IN"
	}
	if in.Timezone == "" {
		in.Timezone = "Asia/Kolkata"
	}
	if _, err := time.LoadLocation(in.Timezone); err != nil {
		return LocationDTO{}, fmt.Errorf("%w: invalid IANA timezone", ErrValidation)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return LocationDTO{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	row, err := qtx.CreateLocation(ctx, db.CreateLocationParams{
		OrganizationID: tc.OrganizationID,
		Name:           in.Name,
		City:           strings.TrimSpace(in.City),
		State:          strings.TrimSpace(in.State),
		Country:        strings.TrimSpace(in.Country),
		Timezone:       in.Timezone,
	})
	if err != nil {
		return LocationDTO{}, mapDBErr(err)
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &tc.OrganizationID,
		ActorUserID:    &tc.UserID,
		Action:         "location.created",
		ResourceType:   "location",
		ResourceID:     row.ID.String(),
		Metadata:       map[string]any{"name": row.Name},
	}); err != nil {
		return LocationDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return LocationDTO{}, fmt.Errorf("commit tx: %w", err)
	}
	return LocationDTO{
		ID:             row.ID,
		OrganizationID: row.OrganizationID,
		Name:           row.Name,
		City:           row.City,
		State:          row.State,
		Country:        row.Country,
		Timezone:       row.Timezone,
		IsActive:       row.IsActive,
		CreatedAt:      row.CreatedAt,
	}, nil
}

func (s *Service) ListLocations(ctx context.Context, tc tenancy.TenantContext, limit, offset int32) ([]LocationDTO, error) {
	if !tc.HasPermission(tenancy.PermOrgRead) {
		return nil, ErrForbidden
	}
	limit, offset = clampPage(limit, offset)

	rows, err := s.queries.ListLocations(ctx, db.ListLocationsParams{
		OrganizationID: tc.OrganizationID,
		Limit:          limit,
		Offset:         offset,
	})
	if err != nil {
		return nil, fmt.Errorf("list locations: %w", err)
	}
	out := make([]LocationDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, LocationDTO{
			ID:             r.ID,
			OrganizationID: r.OrganizationID,
			Name:           r.Name,
			City:           r.City,
			State:          r.State,
			Country:        r.Country,
			Timezone:       r.Timezone,
			IsActive:       r.IsActive,
			CreatedAt:      r.CreatedAt,
		})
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
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrConflict
	}
	return err
}
