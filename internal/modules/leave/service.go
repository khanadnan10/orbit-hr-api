package leave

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
	ErrForbidden           = errors.New("forbidden")
	ErrValidation          = errors.New("validation failed")
	ErrNotFound            = errors.New("not found")
	ErrConflict            = errors.New("conflict")
	ErrInsufficientBalance = errors.New("insufficient leave balance")
)

type LeaveTypeDTO struct {
	ID                   uuid.UUID `json:"id"`
	OrganizationID       uuid.UUID `json:"organization_id"`
	Code                 string    `json:"code"`
	Name                 string    `json:"name"`
	IsPaid               bool      `json:"is_paid"`
	AllowHalfDay         bool      `json:"allow_half_day"`
	AllowNegativeBalance bool      `json:"allow_negative_balance"`
	MaxDaysPerYear       string    `json:"max_days_per_year"`
	ExcludeWeekends      bool      `json:"exclude_weekends"`
	ExcludeHolidays      bool      `json:"exclude_holidays"`
	IsActive             bool      `json:"is_active"`
}

type HolidayDTO struct {
	ID             uuid.UUID  `json:"id"`
	OrganizationID uuid.UUID  `json:"organization_id"`
	LocationID     *uuid.UUID `json:"location_id,omitempty"`
	HolidayDate    string     `json:"holiday_date"`
	Name           string     `json:"name"`
	IsOptional     bool       `json:"is_optional"`
}

type LeaveBalanceDTO struct {
	ID            uuid.UUID `json:"id"`
	EmployeeID    uuid.UUID `json:"employee_id"`
	LeaveTypeID   uuid.UUID `json:"leave_type_id"`
	LeaveTypeCode string    `json:"leave_type_code,omitempty"`
	LeaveTypeName string    `json:"leave_type_name,omitempty"`
	Year          int32     `json:"year"`
	AvailableDays string    `json:"available_days"`
	PendingDays   string    `json:"pending_days"`
	UsedDays      string    `json:"used_days"`
}

type LeaveRequestDTO struct {
	ID              uuid.UUID  `json:"id"`
	OrganizationID  uuid.UUID  `json:"organization_id"`
	EmployeeID      uuid.UUID  `json:"employee_id"`
	LeaveTypeID     uuid.UUID  `json:"leave_type_id"`
	StartDate       string     `json:"start_date"`
	EndDate         string     `json:"end_date"`
	IsHalfDay       bool       `json:"is_half_day"`
	DaysCount       string     `json:"days_count"`
	Reason          string     `json:"reason,omitempty"`
	Status          string     `json:"status"`
	DecidedByUserID *uuid.UUID `json:"decided_by_user_id,omitempty"`
	DecidedAt       *time.Time `json:"decided_at,omitempty"`
	DecisionReason  string     `json:"decision_reason,omitempty"`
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

type CreateLeaveTypeInput struct {
	Code                 string
	Name                 string
	IsPaid               bool
	AllowHalfDay         bool
	AllowNegativeBalance bool
	MaxDaysPerYear       string
	ExcludeWeekends      bool
	ExcludeHolidays      bool
}

func (s *Service) CreateLeaveType(ctx context.Context, tc tenancy.TenantContext, in CreateLeaveTypeInput) (LeaveTypeDTO, error) {
	if !tc.HasPermission(tenancy.PermLeaveManage) {
		return LeaveTypeDTO{}, ErrForbidden
	}
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	in.Name = strings.TrimSpace(in.Name)
	if in.Code == "" || in.Name == "" {
		return LeaveTypeDTO{}, fmt.Errorf("%w: code and name are required", ErrValidation)
	}
	if in.MaxDaysPerYear == "" {
		in.MaxDaysPerYear = "0"
	}
	maxH, err := parseDecimalToHundredths(in.MaxDaysPerYear)
	if err != nil || maxH < 0 {
		return LeaveTypeDTO{}, fmt.Errorf("%w: invalid max_days_per_year", ErrValidation)
	}

	row, err := s.queries.CreateLeaveType(ctx, db.CreateLeaveTypeParams{
		OrganizationID:       tc.OrganizationID,
		Code:                 in.Code,
		Name:                 in.Name,
		IsPaid:               in.IsPaid,
		AllowHalfDay:         in.AllowHalfDay,
		AllowNegativeBalance: in.AllowNegativeBalance,
		MaxDaysPerYear:       hundredthsToNumeric(maxH),
		ExcludeWeekends:      in.ExcludeWeekends,
		ExcludeHolidays:      in.ExcludeHolidays,
	})
	if err != nil {
		return LeaveTypeDTO{}, mapDBErr(err)
	}
	return toLeaveTypeDTO(row), nil
}

func (s *Service) ListLeaveTypes(ctx context.Context, tc tenancy.TenantContext, limit, offset int32) ([]LeaveTypeDTO, error) {
	if !tc.HasPermission(tenancy.PermLeaveRead) {
		return nil, ErrForbidden
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := s.queries.ListLeaveTypes(ctx, db.ListLeaveTypesParams{
		OrganizationID: tc.OrganizationID,
		Limit:          limit,
		Offset:         offset,
	})
	if err != nil {
		return nil, err
	}
	out := make([]LeaveTypeDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, toLeaveTypeDTO(r))
	}
	return out, nil
}

type CreateHolidayInput struct {
	LocationID  *uuid.UUID
	HolidayDate string
	Name        string
	IsOptional  bool
}

func (s *Service) CreateHoliday(ctx context.Context, tc tenancy.TenantContext, in CreateHolidayInput) (HolidayDTO, error) {
	if !tc.HasPermission(tenancy.PermLeaveManage) {
		return HolidayDTO{}, ErrForbidden
	}
	in.Name = strings.TrimSpace(in.Name)
	d, err := time.Parse("2006-01-02", in.HolidayDate)
	if err != nil || in.Name == "" {
		return HolidayDTO{}, fmt.Errorf("%w: valid holiday_date (YYYY-MM-DD) and name are required", ErrValidation)
	}
	row, err := s.queries.CreateHoliday(ctx, db.CreateHolidayParams{
		OrganizationID: tc.OrganizationID,
		LocationID:     toPGUUID(in.LocationID),
		HolidayDate:    pgtype.Date{Time: d, Valid: true},
		Name:           in.Name,
		IsOptional:     in.IsOptional,
	})
	if err != nil {
		return HolidayDTO{}, mapDBErr(err)
	}
	return HolidayDTO{
		ID:             row.ID,
		OrganizationID: row.OrganizationID,
		LocationID:     fromPGUUID(row.LocationID),
		HolidayDate:    row.HolidayDate.Time.Format("2006-01-02"),
		Name:           row.Name,
		IsOptional:     row.IsOptional,
	}, nil
}

func (s *Service) ListHolidays(ctx context.Context, tc tenancy.TenantContext, fromDate, toDate string) ([]HolidayDTO, error) {
	if !tc.HasPermission(tenancy.PermLeaveRead) {
		return nil, ErrForbidden
	}
	from, err := time.Parse("2006-01-02", fromDate)
	if err != nil {
		return nil, fmt.Errorf("%w: from must be YYYY-MM-DD", ErrValidation)
	}
	to, err := time.Parse("2006-01-02", toDate)
	if err != nil {
		return nil, fmt.Errorf("%w: to must be YYYY-MM-DD", ErrValidation)
	}
	rows, err := s.queries.ListHolidays(ctx, db.ListHolidaysParams{
		OrganizationID: tc.OrganizationID,
		HolidayDate:    pgtype.Date{Time: from, Valid: true},
		HolidayDate_2:  pgtype.Date{Time: to, Valid: true},
	})
	if err != nil {
		return nil, err
	}
	out := make([]HolidayDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, HolidayDTO{
			ID:             r.ID,
			OrganizationID: r.OrganizationID,
			LocationID:     fromPGUUID(r.LocationID),
			HolidayDate:    r.HolidayDate.Time.Format("2006-01-02"),
			Name:           r.Name,
			IsOptional:     r.IsOptional,
		})
	}
	return out, nil
}

type GrantBalanceInput struct {
	EmployeeID  uuid.UUID
	LeaveTypeID uuid.UUID
	Year        int32
	Days        string
	Reason      string
}

func (s *Service) GrantBalance(ctx context.Context, tc tenancy.TenantContext, in GrantBalanceInput) (LeaveBalanceDTO, error) {
	if !tc.HasPermission(tenancy.PermLeaveManage) {
		return LeaveBalanceDTO{}, ErrForbidden
	}
	daysH, err := parseDecimalToHundredths(in.Days)
	if err != nil || daysH <= 0 || in.Year < 2000 || in.Year > 2100 {
		return LeaveBalanceDTO{}, fmt.Errorf("%w: valid year and positive days are required", ErrValidation)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return LeaveBalanceDTO{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	bal, err := qtx.UpsertLeaveBalanceGrant(ctx, db.UpsertLeaveBalanceGrantParams{
		OrganizationID: tc.OrganizationID,
		EmployeeID:     in.EmployeeID,
		LeaveTypeID:    in.LeaveTypeID,
		Year:           in.Year,
		AvailableDays:  hundredthsToNumeric(daysH),
	})
	if err != nil {
		return LeaveBalanceDTO{}, mapDBErr(err)
	}

	if _, err := qtx.CreateLeaveBalanceLedger(ctx, db.CreateLeaveBalanceLedgerParams{
		OrganizationID: tc.OrganizationID,
		EmployeeID:     in.EmployeeID,
		LeaveTypeID:    in.LeaveTypeID,
		Year:           in.Year,
		EntryType:      "grant",
		DeltaDays:      hundredthsToNumeric(daysH),
		ReferenceType:  "manual_grant",
		ReferenceID:    bal.ID.String(),
		Reason:         strings.TrimSpace(in.Reason),
		ActorUserID:    pgtype.UUID{Bytes: tc.UserID, Valid: true},
	}); err != nil {
		return LeaveBalanceDTO{}, fmt.Errorf("insert ledger: %w", err)
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &tc.OrganizationID,
		ActorUserID:    &tc.UserID,
		Action:         "leave_balance.granted",
		ResourceType:   "leave_balance",
		ResourceID:     bal.ID.String(),
		Metadata: map[string]any{
			"employee_id": in.EmployeeID.String(),
			"year":        in.Year,
			"days":        formatHundredths(daysH),
		},
	}); err != nil {
		return LeaveBalanceDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return LeaveBalanceDTO{}, fmt.Errorf("commit tx: %w", err)
	}
	return toLeaveBalanceDTO(bal), nil
}

func (s *Service) ListBalances(ctx context.Context, tc tenancy.TenantContext, employeeID uuid.UUID, year int32) ([]LeaveBalanceDTO, error) {
	if !tc.HasPermission(tenancy.PermLeaveRead) {
		return nil, ErrForbidden
	}
	if err := s.requireSelfOrPrivileged(ctx, tc, employeeID); err != nil {
		return nil, err
	}
	rows, err := s.queries.ListLeaveBalancesByEmployee(ctx, db.ListLeaveBalancesByEmployeeParams{
		OrganizationID: tc.OrganizationID,
		EmployeeID:     employeeID,
		Year:           year,
	})
	if err != nil {
		return nil, err
	}
	out := make([]LeaveBalanceDTO, 0, len(rows))
	for _, r := range rows {
		avail, _ := numericToHundredths(r.AvailableDays)
		pend, _ := numericToHundredths(r.PendingDays)
		used, _ := numericToHundredths(r.UsedDays)
		out = append(out, LeaveBalanceDTO{
			ID:            r.ID,
			EmployeeID:    r.EmployeeID,
			LeaveTypeID:   r.LeaveTypeID,
			LeaveTypeCode: r.LeaveTypeCode,
			LeaveTypeName: r.LeaveTypeName,
			Year:          r.Year,
			AvailableDays: formatHundredths(avail),
			PendingDays:   formatHundredths(pend),
			UsedDays:      formatHundredths(used),
		})
	}
	return out, nil
}

type SubmitRequestInput struct {
	EmployeeID     uuid.UUID
	LeaveTypeID    uuid.UUID
	StartDate      string
	EndDate        string
	IsHalfDay      bool
	Reason         string
	IdempotencyKey string
}

func (s *Service) SubmitRequest(ctx context.Context, tc tenancy.TenantContext, in SubmitRequestInput) (LeaveRequestDTO, error) {
	if !tc.HasPermission(tenancy.PermLeaveApply) {
		return LeaveRequestDTO{}, ErrForbidden
	}
	if err := s.requireSelfOrPrivileged(ctx, tc, in.EmployeeID); err != nil {
		return LeaveRequestDTO{}, err
	}

	start, err := time.Parse("2006-01-02", in.StartDate)
	if err != nil {
		return LeaveRequestDTO{}, fmt.Errorf("%w: start_date must be YYYY-MM-DD", ErrValidation)
	}
	end, err := time.Parse("2006-01-02", in.EndDate)
	if err != nil {
		return LeaveRequestDTO{}, fmt.Errorf("%w: end_date must be YYYY-MM-DD", ErrValidation)
	}
	if start.Year() != end.Year() {
		return LeaveRequestDTO{}, fmt.Errorf("%w: leave requests cannot span multiple calendar years", ErrValidation)
	}

	var idem pgtype.Text
	if k := strings.TrimSpace(in.IdempotencyKey); k != "" {
		idem = pgtype.Text{String: k, Valid: true}
		existing, err := s.queries.GetLeaveRequestByIdempotencyKey(ctx, db.GetLeaveRequestByIdempotencyKeyParams{
			OrganizationID: tc.OrganizationID,
			EmployeeID:     in.EmployeeID,
			IdempotencyKey: idem,
		})
		if err == nil {
			return toLeaveRequestDTO(existing), nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return LeaveRequestDTO{}, err
		}
	}

	lt, err := s.queries.GetLeaveTypeByID(ctx, db.GetLeaveTypeByIDParams{
		OrganizationID: tc.OrganizationID,
		ID:             in.LeaveTypeID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return LeaveRequestDTO{}, fmt.Errorf("%w: leave_type_id not found", ErrValidation)
		}
		return LeaveRequestDTO{}, err
	}
	if in.IsHalfDay && !lt.AllowHalfDay {
		return LeaveRequestDTO{}, fmt.Errorf("%w: half-day leave is not allowed for this leave type", ErrValidation)
	}

	holidayMap := make(map[string]bool)
	if lt.ExcludeHolidays {
		hols, err := s.queries.ListHolidays(ctx, db.ListHolidaysParams{
			OrganizationID: tc.OrganizationID,
			HolidayDate:    pgtype.Date{Time: start, Valid: true},
			HolidayDate_2:  pgtype.Date{Time: end, Valid: true},
		})
		if err != nil {
			return LeaveRequestDTO{}, err
		}
		for _, h := range hols {
			if !h.IsOptional {
				holidayMap[h.HolidayDate.Time.Format("2006-01-02")] = true
			}
		}
	}

	daysH, err := CalculateLeaveDaysHundredths(start, end, in.IsHalfDay, lt.ExcludeWeekends, holidayMap)
	if err != nil {
		return LeaveRequestDTO{}, fmt.Errorf("%w: %v", ErrValidation, err)
	}

	year := int32(start.Year())
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return LeaveRequestDTO{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)

	// Re-check idempotency inside transaction
	if idem.Valid {
		existing, err := qtx.GetLeaveRequestByIdempotencyKey(ctx, db.GetLeaveRequestByIdempotencyKeyParams{
			OrganizationID: tc.OrganizationID,
			EmployeeID:     in.EmployeeID,
			IdempotencyKey: idem,
		})
		if err == nil {
			return toLeaveRequestDTO(existing), nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return LeaveRequestDTO{}, err
		}
	}

	// Ensure balance row exists, then lock FOR UPDATE to serialize concurrent submissions for same employee/type/year
	if _, err := qtx.UpsertLeaveBalanceGrant(ctx, db.UpsertLeaveBalanceGrantParams{
		OrganizationID: tc.OrganizationID,
		EmployeeID:     in.EmployeeID,
		LeaveTypeID:    in.LeaveTypeID,
		Year:           year,
		AvailableDays:  hundredthsToNumeric(0),
	}); err != nil {
		return LeaveRequestDTO{}, mapDBErr(err)
	}

	bal, err := qtx.GetLeaveBalanceForUpdate(ctx, db.GetLeaveBalanceForUpdateParams{
		OrganizationID: tc.OrganizationID,
		EmployeeID:     in.EmployeeID,
		LeaveTypeID:    in.LeaveTypeID,
		Year:           year,
	})
	if err != nil {
		return LeaveRequestDTO{}, fmt.Errorf("lock leave balance: %w", err)
	}

	overlaps, err := qtx.CountOverlappingLeaveRequests(ctx, db.CountOverlappingLeaveRequestsParams{
		OrganizationID: tc.OrganizationID,
		EmployeeID:     in.EmployeeID,
		StartDate:      pgtype.Date{Time: start, Valid: true},
		EndDate:        pgtype.Date{Time: end, Valid: true},
	})
	if err != nil {
		return LeaveRequestDTO{}, fmt.Errorf("check overlaps: %w", err)
	}
	if overlaps > 0 {
		return LeaveRequestDTO{}, fmt.Errorf("%w: overlapping leave request exists", ErrConflict)
	}

	availH, _ := numericToHundredths(bal.AvailableDays)
	pendH, _ := numericToHundredths(bal.PendingDays)
	usedH, _ := numericToHundredths(bal.UsedDays)

	if !lt.AllowNegativeBalance && availH < daysH {
		return LeaveRequestDTO{}, ErrInsufficientBalance
	}

	newAvailH := availH - daysH
	newPendH := pendH + daysH

	if _, err := qtx.UpdateLeaveBalanceAmounts(ctx, db.UpdateLeaveBalanceAmountsParams{
		OrganizationID: tc.OrganizationID,
		EmployeeID:     in.EmployeeID,
		LeaveTypeID:    in.LeaveTypeID,
		Year:           year,
		AvailableDays:  hundredthsToNumeric(newAvailH),
		PendingDays:    hundredthsToNumeric(newPendH),
		UsedDays:       hundredthsToNumeric(usedH),
	}); err != nil {
		return LeaveRequestDTO{}, fmt.Errorf("reserve balance: %w", err)
	}

	reqRow, err := qtx.CreateLeaveRequest(ctx, db.CreateLeaveRequestParams{
		OrganizationID: tc.OrganizationID,
		EmployeeID:     in.EmployeeID,
		LeaveTypeID:    in.LeaveTypeID,
		StartDate:      pgtype.Date{Time: start, Valid: true},
		EndDate:        pgtype.Date{Time: end, Valid: true},
		IsHalfDay:      in.IsHalfDay,
		DaysCount:      hundredthsToNumeric(daysH),
		Reason:         strings.TrimSpace(in.Reason),
		IdempotencyKey: idem,
	})
	if err != nil {
		return LeaveRequestDTO{}, mapDBErr(err)
	}

	if _, err := qtx.CreateLeaveBalanceLedger(ctx, db.CreateLeaveBalanceLedgerParams{
		OrganizationID: tc.OrganizationID,
		EmployeeID:     in.EmployeeID,
		LeaveTypeID:    in.LeaveTypeID,
		Year:           year,
		EntryType:      "reserve",
		DeltaDays:      hundredthsToNumeric(-daysH),
		ReferenceType:  "leave_request",
		ReferenceID:    reqRow.ID.String(),
		Reason:         "leave request submitted",
		ActorUserID:    pgtype.UUID{Bytes: tc.UserID, Valid: true},
	}); err != nil {
		return LeaveRequestDTO{}, fmt.Errorf("insert reserve ledger: %w", err)
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &tc.OrganizationID,
		ActorUserID:    &tc.UserID,
		Action:         "leave_request.submitted",
		ResourceType:   "leave_request",
		ResourceID:     reqRow.ID.String(),
		Metadata: map[string]any{
			"days": formatHundredths(daysH),
		},
	}); err != nil {
		return LeaveRequestDTO{}, err
	}

	if err := s.outbox.Enqueue(ctx, qtx, &tc.OrganizationID, "leave.requested", "leave_req:"+reqRow.ID.String(), map[string]any{
		"leave_request_id": reqRow.ID.String(),
		"employee_id":      in.EmployeeID.String(),
		"days":             formatHundredths(daysH),
	}); err != nil {
		return LeaveRequestDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return LeaveRequestDTO{}, fmt.Errorf("commit tx: %w", err)
	}
	return toLeaveRequestDTO(reqRow), nil
}

func (s *Service) DecideRequest(ctx context.Context, tc tenancy.TenantContext, requestID uuid.UUID, decision, reason string) (LeaveRequestDTO, error) {
	if !tc.HasPermission(tenancy.PermLeaveApprove) {
		return LeaveRequestDTO{}, ErrForbidden
	}
	if decision != "approved" && decision != "rejected" {
		return LeaveRequestDTO{}, fmt.Errorf("%w: decision must be approved or rejected", ErrValidation)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return LeaveRequestDTO{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	reqRow, err := qtx.GetLeaveRequestByIDForUpdate(ctx, db.GetLeaveRequestByIDForUpdateParams{
		OrganizationID: tc.OrganizationID,
		ID:             requestID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return LeaveRequestDTO{}, ErrNotFound
		}
		return LeaveRequestDTO{}, err
	}

	// Idempotent repeat of same decision
	if reqRow.Status == decision {
		return toLeaveRequestDTO(reqRow), nil
	}
	if reqRow.Status != "pending" {
		return LeaveRequestDTO{}, fmt.Errorf("%w: leave request is already %s", ErrConflict, reqRow.Status)
	}

	year := int32(reqRow.StartDate.Time.Year())
	bal, err := qtx.GetLeaveBalanceForUpdate(ctx, db.GetLeaveBalanceForUpdateParams{
		OrganizationID: tc.OrganizationID,
		EmployeeID:     reqRow.EmployeeID,
		LeaveTypeID:    reqRow.LeaveTypeID,
		Year:           year,
	})
	if err != nil {
		return LeaveRequestDTO{}, fmt.Errorf("lock balance: %w", err)
	}

	daysH, _ := numericToHundredths(reqRow.DaysCount)
	availH, _ := numericToHundredths(bal.AvailableDays)
	pendH, _ := numericToHundredths(bal.PendingDays)
	usedH, _ := numericToHundredths(bal.UsedDays)

	var entryType string
	var deltaH int64
	if decision == "approved" {
		pendH -= daysH
		usedH += daysH
		entryType = "commit"
		deltaH = 0
	} else {
		pendH -= daysH
		availH += daysH
		entryType = "release"
		deltaH = daysH
	}

	if _, err := qtx.UpdateLeaveBalanceAmounts(ctx, db.UpdateLeaveBalanceAmountsParams{
		OrganizationID: tc.OrganizationID,
		EmployeeID:     reqRow.EmployeeID,
		LeaveTypeID:    reqRow.LeaveTypeID,
		Year:           year,
		AvailableDays:  hundredthsToNumeric(availH),
		PendingDays:    hundredthsToNumeric(pendH),
		UsedDays:       hundredthsToNumeric(usedH),
	}); err != nil {
		return LeaveRequestDTO{}, fmt.Errorf("update balance: %w", err)
	}

	decided, err := qtx.DecideLeaveRequest(ctx, db.DecideLeaveRequestParams{
		OrganizationID:  tc.OrganizationID,
		ID:              requestID,
		Status:          decision,
		DecidedByUserID: pgtype.UUID{Bytes: tc.UserID, Valid: true},
		DecisionReason:  strings.TrimSpace(reason),
	})
	if err != nil {
		return LeaveRequestDTO{}, err
	}

	if _, err := qtx.CreateLeaveBalanceLedger(ctx, db.CreateLeaveBalanceLedgerParams{
		OrganizationID: tc.OrganizationID,
		EmployeeID:     reqRow.EmployeeID,
		LeaveTypeID:    reqRow.LeaveTypeID,
		Year:           year,
		EntryType:      entryType,
		DeltaDays:      hundredthsToNumeric(deltaH),
		ReferenceType:  "leave_request",
		ReferenceID:    requestID.String(),
		Reason:         strings.TrimSpace(reason),
		ActorUserID:    pgtype.UUID{Bytes: tc.UserID, Valid: true},
	}); err != nil {
		return LeaveRequestDTO{}, fmt.Errorf("insert ledger: %w", err)
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &tc.OrganizationID,
		ActorUserID:    &tc.UserID,
		Action:         "leave_request." + decision,
		ResourceType:   "leave_request",
		ResourceID:     requestID.String(),
	}); err != nil {
		return LeaveRequestDTO{}, err
	}

	if err := s.outbox.Enqueue(ctx, qtx, &tc.OrganizationID, "leave."+decision, "leave_decision:"+requestID.String()+":"+decision, map[string]any{
		"leave_request_id": requestID.String(),
		"status":           decision,
	}); err != nil {
		return LeaveRequestDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return LeaveRequestDTO{}, fmt.Errorf("commit tx: %w", err)
	}
	return toLeaveRequestDTO(decided), nil
}

// CancelRequest cancels a pending or approved leave request and releases its days back to available_days.
func (s *Service) CancelRequest(ctx context.Context, tc tenancy.TenantContext, requestID uuid.UUID, reason string) (LeaveRequestDTO, error) {
	if !tc.HasPermission(tenancy.PermLeaveApply) {
		return LeaveRequestDTO{}, ErrForbidden
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return LeaveRequestDTO{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	reqRow, err := qtx.GetLeaveRequestByIDForUpdate(ctx, db.GetLeaveRequestByIDForUpdateParams{
		OrganizationID: tc.OrganizationID,
		ID:             requestID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return LeaveRequestDTO{}, ErrNotFound
		}
		return LeaveRequestDTO{}, err
	}

	if err := s.requireSelfOrPrivileged(ctx, tc, reqRow.EmployeeID); err != nil {
		return LeaveRequestDTO{}, err
	}

	if reqRow.Status == "cancelled" {
		return toLeaveRequestDTO(reqRow), nil
	}
	if reqRow.Status != "pending" && reqRow.Status != "approved" {
		return LeaveRequestDTO{}, fmt.Errorf("%w: cannot cancel %s leave request", ErrConflict, reqRow.Status)
	}

	year := int32(reqRow.StartDate.Time.Year())
	bal, err := qtx.GetLeaveBalanceForUpdate(ctx, db.GetLeaveBalanceForUpdateParams{
		OrganizationID: tc.OrganizationID,
		EmployeeID:     reqRow.EmployeeID,
		LeaveTypeID:    reqRow.LeaveTypeID,
		Year:           year,
	})
	if err != nil {
		return LeaveRequestDTO{}, fmt.Errorf("lock balance: %w", err)
	}

	daysH, _ := numericToHundredths(reqRow.DaysCount)
	availH, _ := numericToHundredths(bal.AvailableDays)
	pendH, _ := numericToHundredths(bal.PendingDays)
	usedH, _ := numericToHundredths(bal.UsedDays)

	if reqRow.Status == "pending" {
		pendH -= daysH
	} else {
		usedH -= daysH
	}
	availH += daysH

	if _, err := qtx.UpdateLeaveBalanceAmounts(ctx, db.UpdateLeaveBalanceAmountsParams{
		OrganizationID: tc.OrganizationID,
		EmployeeID:     reqRow.EmployeeID,
		LeaveTypeID:    reqRow.LeaveTypeID,
		Year:           year,
		AvailableDays:  hundredthsToNumeric(availH),
		PendingDays:    hundredthsToNumeric(pendH),
		UsedDays:       hundredthsToNumeric(usedH),
	}); err != nil {
		return LeaveRequestDTO{}, fmt.Errorf("release balance: %w", err)
	}

	cancelled, err := qtx.DecideLeaveRequest(ctx, db.DecideLeaveRequestParams{
		OrganizationID:  tc.OrganizationID,
		ID:              requestID,
		Status:          "cancelled",
		DecidedByUserID: pgtype.UUID{Bytes: tc.UserID, Valid: true},
		DecisionReason:  strings.TrimSpace(reason),
	})
	if err != nil {
		return LeaveRequestDTO{}, err
	}

	if _, err := qtx.CreateLeaveBalanceLedger(ctx, db.CreateLeaveBalanceLedgerParams{
		OrganizationID: tc.OrganizationID,
		EmployeeID:     reqRow.EmployeeID,
		LeaveTypeID:    reqRow.LeaveTypeID,
		Year:           year,
		EntryType:      "release",
		DeltaDays:      hundredthsToNumeric(daysH),
		ReferenceType:  "leave_request",
		ReferenceID:    requestID.String(),
		Reason:         strings.TrimSpace(reason),
		ActorUserID:    pgtype.UUID{Bytes: tc.UserID, Valid: true},
	}); err != nil {
		return LeaveRequestDTO{}, fmt.Errorf("insert release ledger: %w", err)
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &tc.OrganizationID,
		ActorUserID:    &tc.UserID,
		Action:         "leave_request.cancelled",
		ResourceType:   "leave_request",
		ResourceID:     requestID.String(),
	}); err != nil {
		return LeaveRequestDTO{}, err
	}

	if err := s.outbox.Enqueue(ctx, qtx, &tc.OrganizationID, "leave.cancelled", "leave_cancel:"+requestID.String(), map[string]any{
		"leave_request_id": requestID.String(),
	}); err != nil {
		return LeaveRequestDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return LeaveRequestDTO{}, fmt.Errorf("commit tx: %w", err)
	}
	return toLeaveRequestDTO(cancelled), nil
}

func (s *Service) ListRequests(ctx context.Context, tc tenancy.TenantContext, empID *uuid.UUID, status string, limit, offset int32) ([]LeaveRequestDTO, error) {
	if !tc.HasPermission(tenancy.PermLeaveRead) {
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
	rows, err := s.queries.ListLeaveRequests(ctx, db.ListLeaveRequestsParams{
		OrganizationID: tc.OrganizationID,
		Limit:          limit,
		Offset:         offset,
		EmployeeID:     toPGUUID(empID),
		Status:         st,
	})
	if err != nil {
		return nil, err
	}
	out := make([]LeaveRequestDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, toLeaveRequestDTO(r))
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

func toLeaveTypeDTO(r db.LeaveType) LeaveTypeDTO {
	maxH, _ := numericToHundredths(r.MaxDaysPerYear)
	return LeaveTypeDTO{
		ID:                   r.ID,
		OrganizationID:       r.OrganizationID,
		Code:                 r.Code,
		Name:                 r.Name,
		IsPaid:               r.IsPaid,
		AllowHalfDay:         r.AllowHalfDay,
		AllowNegativeBalance: r.AllowNegativeBalance,
		MaxDaysPerYear:       formatHundredths(maxH),
		ExcludeWeekends:      r.ExcludeWeekends,
		ExcludeHolidays:      r.ExcludeHolidays,
		IsActive:             r.IsActive,
	}
}

func toLeaveBalanceDTO(b db.LeaveBalance) LeaveBalanceDTO {
	avail, _ := numericToHundredths(b.AvailableDays)
	pend, _ := numericToHundredths(b.PendingDays)
	used, _ := numericToHundredths(b.UsedDays)
	return LeaveBalanceDTO{
		ID:            b.ID,
		EmployeeID:    b.EmployeeID,
		LeaveTypeID:   b.LeaveTypeID,
		Year:          b.Year,
		AvailableDays: formatHundredths(avail),
		PendingDays:   formatHundredths(pend),
		UsedDays:      formatHundredths(used),
	}
}

func toLeaveRequestDTO(r db.LeaveRequest) LeaveRequestDTO {
	daysH, _ := numericToHundredths(r.DaysCount)
	var decAt *time.Time
	if r.DecidedAt.Valid {
		t := r.DecidedAt.Time
		decAt = &t
	}
	return LeaveRequestDTO{
		ID:              r.ID,
		OrganizationID:  r.OrganizationID,
		EmployeeID:      r.EmployeeID,
		LeaveTypeID:     r.LeaveTypeID,
		StartDate:       r.StartDate.Time.Format("2006-01-02"),
		EndDate:         r.EndDate.Time.Format("2006-01-02"),
		IsHalfDay:       r.IsHalfDay,
		DaysCount:       formatHundredths(daysH),
		Reason:          r.Reason,
		Status:          r.Status,
		DecidedByUserID: fromPGUUID(r.DecidedByUserID),
		DecidedAt:       decAt,
		DecisionReason:  r.DecisionReason,
		CreatedAt:       r.CreatedAt,
	}
}
