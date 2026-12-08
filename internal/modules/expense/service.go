package expense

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
	ErrNotFound   = errors.New("expense claim not found")
	ErrConflict   = errors.New("conflict")
)

type ClaimDTO struct {
	ID                uuid.UUID  `json:"id"`
	OrganizationID    uuid.UUID  `json:"organization_id"`
	EmployeeID        uuid.UUID  `json:"employee_id"`
	Category          string     `json:"category"`
	Amount            string     `json:"amount"`
	Currency          string     `json:"currency"`
	ExpenseDate       string     `json:"expense_date"`
	Description       string     `json:"description"`
	ReceiptDocumentID *uuid.UUID `json:"receipt_document_id,omitempty"`
	Status            string     `json:"status"`
	DecidedByUserID   *uuid.UUID `json:"decided_by_user_id,omitempty"`
	DecidedAt         *time.Time `json:"decided_at,omitempty"`
	DecisionReason    string     `json:"decision_reason,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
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

type SubmitInput struct {
	EmployeeID        uuid.UUID
	Category          string
	Amount            string
	Currency          string
	ExpenseDate       string
	Description       string
	ReceiptDocumentID *uuid.UUID
	IdempotencyKey    string
}

func (s *Service) Submit(ctx context.Context, tc tenancy.TenantContext, in SubmitInput) (ClaimDTO, error) {
	if !tc.HasPermission(tenancy.PermExpenseSubmit) {
		return ClaimDTO{}, ErrForbidden
	}
	if err := s.requireSelfOrPrivileged(ctx, tc, in.EmployeeID); err != nil {
		return ClaimDTO{}, err
	}

	switch in.Category {
	case "travel", "meals", "lodging", "equipment", "other":
	default:
		return ClaimDTO{}, fmt.Errorf("%w: invalid category", ErrValidation)
	}
	if in.Currency == "" {
		in.Currency = "INR"
	}
	in.Currency = strings.ToUpper(strings.TrimSpace(in.Currency))
	in.Description = strings.TrimSpace(in.Description)
	if len(in.Currency) != 3 || in.Description == "" {
		return ClaimDTO{}, fmt.Errorf("%w: 3-letter currency and description are required", ErrValidation)
	}

	expDate, err := time.Parse("2006-01-02", in.ExpenseDate)
	if err != nil {
		return ClaimDTO{}, fmt.Errorf("%w: expense_date must be YYYY-MM-DD", ErrValidation)
	}

	minor, err := parseMoneyMinor(in.Amount)
	if err != nil || minor <= 0 {
		return ClaimDTO{}, fmt.Errorf("%w: positive amount (up to 2 decimal places) is required", ErrValidation)
	}

	var idem pgtype.Text
	if k := strings.TrimSpace(in.IdempotencyKey); k != "" {
		idem = pgtype.Text{String: k, Valid: true}
		existing, err := s.queries.GetExpenseClaimByIdempotencyKey(ctx, db.GetExpenseClaimByIdempotencyKeyParams{
			OrganizationID: tc.OrganizationID,
			EmployeeID:     in.EmployeeID,
			IdempotencyKey: idem,
		})
		if err == nil {
			return toDTO(existing), nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return ClaimDTO{}, err
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ClaimDTO{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	row, err := qtx.CreateExpenseClaim(ctx, db.CreateExpenseClaimParams{
		OrganizationID:    tc.OrganizationID,
		EmployeeID:        in.EmployeeID,
		Category:          in.Category,
		Amount:            pgtype.Numeric{Int: big.NewInt(minor), Exp: -2, Valid: true},
		Currency:          in.Currency,
		ExpenseDate:       pgtype.Date{Time: expDate, Valid: true},
		Description:       in.Description,
		ReceiptDocumentID: toPGUUID(in.ReceiptDocumentID),
		IdempotencyKey:    idem,
	})
	if err != nil {
		return ClaimDTO{}, mapDBErr(err)
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &tc.OrganizationID,
		ActorUserID:    &tc.UserID,
		Action:         "expense_claim.submitted",
		ResourceType:   "expense_claim",
		ResourceID:     row.ID.String(),
		Metadata: map[string]any{
			"category": in.Category,
			"currency": in.Currency,
		},
	}); err != nil {
		return ClaimDTO{}, err
	}

	if s.outbox != nil {
		if err := s.outbox.Enqueue(ctx, qtx, &tc.OrganizationID, "expense.submitted", "expense_sub:"+row.ID.String(), map[string]any{
			"claim_id":    row.ID.String(),
			"employee_id": in.EmployeeID.String(),
		}); err != nil {
			return ClaimDTO{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return ClaimDTO{}, fmt.Errorf("commit tx: %w", err)
	}
	return toDTO(row), nil
}

func (s *Service) Decide(ctx context.Context, tc tenancy.TenantContext, claimID uuid.UUID, decision, reason string) (ClaimDTO, error) {
	if !tc.HasPermission(tenancy.PermExpenseApprove) {
		return ClaimDTO{}, ErrForbidden
	}
	switch decision {
	case "approved", "rejected", "reimbursed":
	default:
		return ClaimDTO{}, fmt.Errorf("%w: invalid decision", ErrValidation)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ClaimDTO{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	existing, err := qtx.GetExpenseClaimForUpdate(ctx, db.GetExpenseClaimForUpdateParams{
		OrganizationID: tc.OrganizationID,
		ID:             claimID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ClaimDTO{}, ErrNotFound
		}
		return ClaimDTO{}, err
	}

	if existing.Status == decision {
		return toDTO(existing), nil
	}
	validTransition := (existing.Status == "pending" && (decision == "approved" || decision == "rejected")) ||
		(existing.Status == "approved" && decision == "reimbursed")
	if !validTransition {
		return ClaimDTO{}, fmt.Errorf("%w: cannot transition expense claim from %s to %s", ErrConflict, existing.Status, decision)
	}

	decided, err := qtx.DecideExpenseClaim(ctx, db.DecideExpenseClaimParams{
		OrganizationID:  tc.OrganizationID,
		ID:              claimID,
		Status:          decision,
		DecidedByUserID: pgtype.UUID{Bytes: tc.UserID, Valid: true},
		DecisionReason:  strings.TrimSpace(reason),
	})
	if err != nil {
		return ClaimDTO{}, err
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &tc.OrganizationID,
		ActorUserID:    &tc.UserID,
		Action:         "expense_claim." + decision,
		ResourceType:   "expense_claim",
		ResourceID:     claimID.String(),
	}); err != nil {
		return ClaimDTO{}, err
	}

	if s.outbox != nil {
		if err := s.outbox.Enqueue(ctx, qtx, &tc.OrganizationID, "expense."+decision, "expense_dec:"+claimID.String()+":"+decision, map[string]any{
			"claim_id": claimID.String(),
			"status":   decision,
		}); err != nil {
			return ClaimDTO{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return ClaimDTO{}, fmt.Errorf("commit tx: %w", err)
	}
	return toDTO(decided), nil
}

func (s *Service) List(ctx context.Context, tc tenancy.TenantContext, empID *uuid.UUID, status string, limit, offset int32) ([]ClaimDTO, error) {
	if !tc.HasPermission(tenancy.PermExpenseRead) {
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

	rows, err := s.queries.ListExpenseClaims(ctx, db.ListExpenseClaimsParams{
		OrganizationID: tc.OrganizationID,
		Limit:          limit,
		Offset:         offset,
		EmployeeID:     toPGUUID(empID),
		Status:         st,
	})
	if err != nil {
		return nil, err
	}
	out := make([]ClaimDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, toDTO(r))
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

func formatMoney(n pgtype.Numeric) string {
	if !n.Valid || n.Int == nil {
		return "0.00"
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
	val := v.Int64()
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

func toDTO(c db.ExpenseClaim) ClaimDTO {
	var decAt *time.Time
	if c.DecidedAt.Valid {
		t := c.DecidedAt.Time
		decAt = &t
	}
	return ClaimDTO{
		ID:                c.ID,
		OrganizationID:    c.OrganizationID,
		EmployeeID:        c.EmployeeID,
		Category:          c.Category,
		Amount:            formatMoney(c.Amount),
		Currency:          c.Currency,
		ExpenseDate:       c.ExpenseDate.Time.Format("2006-01-02"),
		Description:       c.Description,
		ReceiptDocumentID: fromPGUUID(c.ReceiptDocumentID),
		Status:            c.Status,
		DecidedByUserID:   fromPGUUID(c.DecidedByUserID),
		DecidedAt:         decAt,
		DecisionReason:    c.DecisionReason,
		CreatedAt:         c.CreatedAt,
	}
}
