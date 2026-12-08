package payroll

import (
	"context"
	"errors"
	"fmt"
	"math/big"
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

type SalaryStructureDTO struct {
	ID               uuid.UUID `json:"id"`
	OrganizationID   uuid.UUID `json:"organization_id"`
	EmployeeID       uuid.UUID `json:"employee_id"`
	Currency         string    `json:"currency"`
	BasicAmount      string    `json:"basic_amount"`
	HRAAmount        string    `json:"hra_amount"`
	AllowancesAmount string    `json:"allowances_amount"`
	DeductionsAmount string    `json:"deductions_amount"`
	EffectiveFrom    string    `json:"effective_from"`
	IsActive         bool      `json:"is_active"`
}

type PayrollRunDTO struct {
	ID                uuid.UUID  `json:"id"`
	OrganizationID    uuid.UUID  `json:"organization_id"`
	Year              int32      `json:"year"`
	Month             int32      `json:"month"`
	Status            string     `json:"status"`
	FinalizedByUserID *uuid.UUID `json:"finalized_by_user_id,omitempty"`
	FinalizedAt       *time.Time `json:"finalized_at,omitempty"`
	PayslipsCount     int        `json:"payslips_count,omitempty"`
}

type PayslipDTO struct {
	ID               uuid.UUID `json:"id"`
	OrganizationID   uuid.UUID `json:"organization_id"`
	PayrollRunID     uuid.UUID `json:"payroll_run_id"`
	EmployeeID       uuid.UUID `json:"employee_id"`
	Currency         string    `json:"currency"`
	GrossAmount      string    `json:"gross_amount"`
	DeductionsAmount string    `json:"deductions_amount"`
	NetAmount        string    `json:"net_amount"`
	CreatedAt        time.Time `json:"created_at"`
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

type SetSalaryInput struct {
	EmployeeID       uuid.UUID
	Currency         string
	BasicAmount      string
	HRAAmount        string
	AllowancesAmount string
	DeductionsAmount string
	EffectiveFrom    string
}

func (s *Service) SetSalaryStructure(ctx context.Context, tc tenancy.TenantContext, in SetSalaryInput) (SalaryStructureDTO, error) {
	if !tc.HasPermission(tenancy.PermPayrollManage) {
		return SalaryStructureDTO{}, ErrForbidden
	}
	if in.Currency == "" {
		in.Currency = "INR"
	}
	in.Currency = strings.ToUpper(strings.TrimSpace(in.Currency))
	if len(in.Currency) != 3 {
		return SalaryStructureDTO{}, fmt.Errorf("%w: currency must be 3 letters", ErrValidation)
	}
	effDate, err := time.Parse("2006-01-02", in.EffectiveFrom)
	if err != nil {
		return SalaryStructureDTO{}, fmt.Errorf("%w: effective_from must be YYYY-MM-DD", ErrValidation)
	}

	basic, err := parseMoneyMinor(defaultZero(in.BasicAmount))
	if err != nil || basic < 0 {
		return SalaryStructureDTO{}, fmt.Errorf("%w: invalid basic_amount", ErrValidation)
	}
	hra, err := parseMoneyMinor(defaultZero(in.HRAAmount))
	if err != nil || hra < 0 {
		return SalaryStructureDTO{}, fmt.Errorf("%w: invalid hra_amount", ErrValidation)
	}
	allow, err := parseMoneyMinor(defaultZero(in.AllowancesAmount))
	if err != nil || allow < 0 {
		return SalaryStructureDTO{}, fmt.Errorf("%w: invalid allowances_amount", ErrValidation)
	}
	deduct, err := parseMoneyMinor(defaultZero(in.DeductionsAmount))
	if err != nil || deduct < 0 {
		return SalaryStructureDTO{}, fmt.Errorf("%w: invalid deductions_amount", ErrValidation)
	}
	if basic+hra+allow < deduct {
		return SalaryStructureDTO{}, fmt.Errorf("%w: deductions cannot exceed gross salary", ErrValidation)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return SalaryStructureDTO{}, err
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	if err := qtx.DeactivateEmployeeSalaryStructures(ctx, db.DeactivateEmployeeSalaryStructuresParams{
		OrganizationID: tc.OrganizationID,
		EmployeeID:     in.EmployeeID,
	}); err != nil {
		return SalaryStructureDTO{}, err
	}

	row, err := qtx.CreateSalaryStructure(ctx, db.CreateSalaryStructureParams{
		OrganizationID:   tc.OrganizationID,
		EmployeeID:       in.EmployeeID,
		Currency:         in.Currency,
		BasicAmount:      minorToNumeric(basic),
		HraAmount:        minorToNumeric(hra),
		AllowancesAmount: minorToNumeric(allow),
		DeductionsAmount: minorToNumeric(deduct),
		EffectiveFrom:    pgtype.Date{Time: effDate, Valid: true},
	})
	if err != nil {
		return SalaryStructureDTO{}, mapDBErr(err)
	}

	// Never log salary amounts in audit metadata
	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &tc.OrganizationID,
		ActorUserID:    &tc.UserID,
		Action:         "salary_structure.updated",
		ResourceType:   "salary_structure",
		ResourceID:     row.ID.String(),
		Metadata: map[string]any{
			"employee_id": in.EmployeeID.String(),
			"currency":    in.Currency,
		},
	}); err != nil {
		return SalaryStructureDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return SalaryStructureDTO{}, err
	}
	return toSalaryDTO(row), nil
}

func (s *Service) ListEmployeeSalaries(ctx context.Context, tc tenancy.TenantContext, empID uuid.UUID) ([]SalaryStructureDTO, error) {
	if !tc.HasPermission(tenancy.PermPayrollRead) {
		return nil, ErrForbidden
	}
	if err := s.requireSelfOrPrivileged(ctx, tc, empID); err != nil {
		return nil, err
	}
	rows, err := s.queries.ListEmployeeSalaryStructures(ctx, db.ListEmployeeSalaryStructuresParams{
		OrganizationID: tc.OrganizationID,
		EmployeeID:     empID,
	})
	if err != nil {
		return nil, err
	}
	out := make([]SalaryStructureDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, toSalaryDTO(r))
	}
	return out, nil
}

func (s *Service) CreatePayrollRun(ctx context.Context, tc tenancy.TenantContext, year, month int32) (PayrollRunDTO, error) {
	if !tc.HasPermission(tenancy.PermPayrollManage) {
		return PayrollRunDTO{}, ErrForbidden
	}
	if year < 2000 || year > 2100 || month < 1 || month > 12 {
		return PayrollRunDTO{}, fmt.Errorf("%w: valid year and month (1..12) are required", ErrValidation)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return PayrollRunDTO{}, err
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	run, err := qtx.CreatePayrollRun(ctx, db.CreatePayrollRunParams{
		OrganizationID: tc.OrganizationID,
		Year:           year,
		Month:          month,
	})
	if err != nil {
		return PayrollRunDTO{}, mapDBErr(err)
	}

	salaries, err := qtx.ListActiveSalaryStructuresByOrg(ctx, tc.OrganizationID)
	if err != nil {
		return PayrollRunDTO{}, err
	}

	for _, sal := range salaries {
		basic := numericToMinor(sal.BasicAmount)
		hra := numericToMinor(sal.HraAmount)
		allow := numericToMinor(sal.AllowancesAmount)
		deduct := numericToMinor(sal.DeductionsAmount)
		gross := basic + hra + allow
		net := gross - deduct
		if net < 0 {
			net = 0
		}
		if _, err := qtx.CreatePayslip(ctx, db.CreatePayslipParams{
			OrganizationID:   tc.OrganizationID,
			PayrollRunID:     run.ID,
			EmployeeID:       sal.EmployeeID,
			Currency:         sal.Currency,
			GrossAmount:      minorToNumeric(gross),
			DeductionsAmount: minorToNumeric(deduct),
			NetAmount:        minorToNumeric(net),
		}); err != nil {
			return PayrollRunDTO{}, fmt.Errorf("create payslip: %w", err)
		}
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &tc.OrganizationID,
		ActorUserID:    &tc.UserID,
		Action:         "payroll_run.created",
		ResourceType:   "payroll_run",
		ResourceID:     run.ID.String(),
		Metadata: map[string]any{
			"year":           year,
			"month":          month,
			"payslips_count": len(salaries),
		},
	}); err != nil {
		return PayrollRunDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return PayrollRunDTO{}, err
	}
	dto := toRunDTO(run)
	dto.PayslipsCount = len(salaries)
	return dto, nil
}

func (s *Service) FinalizePayrollRun(ctx context.Context, tc tenancy.TenantContext, runID uuid.UUID) (PayrollRunDTO, error) {
	if !tc.HasPermission(tenancy.PermPayrollManage) {
		return PayrollRunDTO{}, ErrForbidden
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return PayrollRunDTO{}, err
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	existing, err := qtx.GetPayrollRunForUpdate(ctx, db.GetPayrollRunForUpdateParams{
		OrganizationID: tc.OrganizationID,
		ID:             runID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PayrollRunDTO{}, ErrNotFound
		}
		return PayrollRunDTO{}, err
	}
	if existing.Status == "finalized" {
		return toRunDTO(existing), nil
	}

	finalized, err := qtx.FinalizePayrollRun(ctx, db.FinalizePayrollRunParams{
		OrganizationID:    tc.OrganizationID,
		ID:                runID,
		FinalizedByUserID: pgtype.UUID{Bytes: tc.UserID, Valid: true},
	})
	if err != nil {
		return PayrollRunDTO{}, err
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &tc.OrganizationID,
		ActorUserID:    &tc.UserID,
		Action:         "payroll_run.finalized",
		ResourceType:   "payroll_run",
		ResourceID:     runID.String(),
	}); err != nil {
		return PayrollRunDTO{}, err
	}

	if s.outbox != nil {
		if err := s.outbox.Enqueue(ctx, qtx, &tc.OrganizationID, "payroll.finalized", "payroll_fin:"+runID.String(), map[string]any{
			"payroll_run_id": runID.String(),
			"year":           finalized.Year,
			"month":          finalized.Month,
		}); err != nil {
			return PayrollRunDTO{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return PayrollRunDTO{}, err
	}
	return toRunDTO(finalized), nil
}

func (s *Service) ListPayslips(ctx context.Context, tc tenancy.TenantContext, empID, runID *uuid.UUID, limit, offset int32) ([]PayslipDTO, error) {
	if !tc.HasPermission(tenancy.PermPayrollRead) {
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
	rows, err := s.queries.ListPayslips(ctx, db.ListPayslipsParams{
		OrganizationID: tc.OrganizationID,
		Limit:          limit,
		Offset:         offset,
		EmployeeID:     toPGUUID(empID),
		PayrollRunID:   toPGUUID(runID),
	})
	if err != nil {
		return nil, err
	}
	out := make([]PayslipDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, toPayslipDTO(r))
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

func defaultZero(s string) string {
	if strings.TrimSpace(s) == "" {
		return "0.00"
	}
	return s
}

func parseMoneyMinor(raw string) (int64, error) {
	var r big.Rat
	if _, ok := r.SetString(raw); !ok {
		return 0, fmt.Errorf("invalid money %q", raw)
	}
	scaled := new(big.Rat).Mul(&r, big.NewRat(100, 1))
	if !scaled.IsInt() {
		return 0, fmt.Errorf("more than 2 decimal places in %q", raw)
	}
	return scaled.Num().Int64(), nil
}

func minorToNumeric(m int64) pgtype.Numeric {
	return pgtype.Numeric{Int: big.NewInt(m), Exp: -2, Valid: true}
}

func numericToMinor(n pgtype.Numeric) int64 {
	if !n.Valid || n.Int == nil {
		return 0
	}
	v := new(big.Int).Set(n.Int)
	exp := n.Exp
	for exp > -2 {
		v.Mul(v, big.NewInt(10))
		exp--
	}
	for exp < -2 {
		v.Div(v, big.NewInt(10))
		exp++
	}
	return v.Int64()
}

func formatMoney(n pgtype.Numeric) string {
	val := numericToMinor(n)
	return fmt.Sprintf("%d.%02d", val/100, val%100)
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

func toSalaryDTO(s db.SalaryStructure) SalaryStructureDTO {
	return SalaryStructureDTO{
		ID:               s.ID,
		OrganizationID:   s.OrganizationID,
		EmployeeID:       s.EmployeeID,
		Currency:         s.Currency,
		BasicAmount:      formatMoney(s.BasicAmount),
		HRAAmount:        formatMoney(s.HraAmount),
		AllowancesAmount: formatMoney(s.AllowancesAmount),
		DeductionsAmount: formatMoney(s.DeductionsAmount),
		EffectiveFrom:    s.EffectiveFrom.Time.Format("2006-01-02"),
		IsActive:         s.IsActive,
	}
}

func toRunDTO(r db.PayrollRun) PayrollRunDTO {
	return PayrollRunDTO{
		ID:                r.ID,
		OrganizationID:    r.OrganizationID,
		Year:              r.Year,
		Month:             r.Month,
		Status:            r.Status,
		FinalizedByUserID: fromPGUUID(r.FinalizedByUserID),
		FinalizedAt:       fromPGTimestamptz(r.FinalizedAt),
	}
}

func toPayslipDTO(p db.Payslip) PayslipDTO {
	return PayslipDTO{
		ID:               p.ID,
		OrganizationID:   p.OrganizationID,
		PayrollRunID:     p.PayrollRunID,
		EmployeeID:       p.EmployeeID,
		Currency:         p.Currency,
		GrossAmount:      formatMoney(p.GrossAmount),
		DeductionsAmount: formatMoney(p.DeductionsAmount),
		NetAmount:        formatMoney(p.NetAmount),
		CreatedAt:        p.CreatedAt,
	}
}
