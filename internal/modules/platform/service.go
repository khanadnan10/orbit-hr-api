package platform

import (
	"context"
	"encoding/json"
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
	"github.com/khanadnan10/orbit-hr-api/internal/modules/tenancy"
)

var (
	ErrForbidden  = errors.New("forbidden")
	ErrValidation = errors.New("validation failed")
	ErrNotFound   = errors.New("not found")
	ErrConflict   = errors.New("conflict")
)

type PlanDTO struct {
	ID           uuid.UUID       `json:"id"`
	Code         string          `json:"code"`
	Name         string          `json:"name"`
	MonthlyPrice string          `json:"monthly_price"`
	Currency     string          `json:"currency"`
	MaxEmployees int32           `json:"max_employees"`
	Features     json.RawMessage `json:"features"`
	IsActive     bool            `json:"is_active"`
}

type SubscriptionDTO struct {
	ID                 uuid.UUID       `json:"id"`
	OrganizationID     uuid.UUID       `json:"organization_id"`
	PlanID             uuid.UUID       `json:"plan_id"`
	PlanCode           string          `json:"plan_code,omitempty"`
	PlanName           string          `json:"plan_name,omitempty"`
	MonthlyPrice       string          `json:"monthly_price,omitempty"`
	Currency           string          `json:"currency,omitempty"`
	MaxEmployees       int32           `json:"max_employees,omitempty"`
	Features           json.RawMessage `json:"features,omitempty"`
	Status             string          `json:"status"`
	CurrentPeriodStart time.Time       `json:"current_period_start"`
	CurrentPeriodEnd   time.Time       `json:"current_period_end"`
}

type SupportAccessGrantDTO struct {
	ID             uuid.UUID  `json:"id"`
	OrganizationID uuid.UUID  `json:"organization_id"`
	OperatorUserID uuid.UUID  `json:"operator_user_id"`
	Reason         string     `json:"reason"`
	ExpiresAt      time.Time  `json:"expires_at"`
	RevokedAt      *time.Time `json:"revoked_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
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

type CreatePlanInput struct {
	Code         string
	Name         string
	MonthlyPrice string
	Currency     string
	MaxEmployees int32
	Features     map[string]bool
}

func (s *Service) CreatePlan(ctx context.Context, actor tenancy.AuthPrincipal, in CreatePlanInput) (PlanDTO, error) {
	if !actor.IsPlatformOperator {
		return PlanDTO{}, ErrForbidden
	}
	in.Code = strings.ToLower(strings.TrimSpace(in.Code))
	in.Name = strings.TrimSpace(in.Name)
	if in.Currency == "" {
		in.Currency = "INR"
	}
	if in.MonthlyPrice == "" {
		in.MonthlyPrice = "0.00"
	}
	if in.Code == "" || in.Name == "" || in.MaxEmployees <= 0 {
		return PlanDTO{}, fmt.Errorf("%w: code, name, and positive max_employees are required", ErrValidation)
	}
	minor, err := parseMoneyMinor(in.MonthlyPrice)
	if err != nil || minor < 0 {
		return PlanDTO{}, fmt.Errorf("%w: invalid monthly_price", ErrValidation)
	}
	featBytes := []byte("{}")
	if len(in.Features) > 0 {
		featBytes, _ = json.Marshal(in.Features)
	}

	row, err := s.queries.CreatePlan(ctx, db.CreatePlanParams{
		Code:         in.Code,
		Name:         in.Name,
		MonthlyPrice: pgtype.Numeric{Int: big.NewInt(minor), Exp: -2, Valid: true},
		Currency:     strings.ToUpper(strings.TrimSpace(in.Currency)),
		MaxEmployees: in.MaxEmployees,
		Features:     featBytes,
	})
	if err != nil {
		return PlanDTO{}, mapDBErr(err)
	}
	return toPlanDTO(row), nil
}

func (s *Service) ListPlans(ctx context.Context, actor tenancy.AuthPrincipal) ([]PlanDTO, error) {
	if !actor.IsPlatformOperator {
		return nil, ErrForbidden
	}
	rows, err := s.queries.ListPlans(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]PlanDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, toPlanDTO(r))
	}
	return out, nil
}

type AssignSubscriptionInput struct {
	OrganizationID uuid.UUID
	PlanID         uuid.UUID
	Status         string
	PeriodDays     int
}

func (s *Service) AssignSubscription(ctx context.Context, actor tenancy.AuthPrincipal, in AssignSubscriptionInput) (SubscriptionDTO, error) {
	if !actor.IsPlatformOperator {
		return SubscriptionDTO{}, ErrForbidden
	}
	switch in.Status {
	case "trialing", "active", "past_due", "cancelled":
	default:
		return SubscriptionDTO{}, fmt.Errorf("%w: invalid subscription status", ErrValidation)
	}
	if in.PeriodDays <= 0 {
		in.PeriodDays = 30
	}

	now := time.Now().UTC()
	end := now.Add(time.Duration(in.PeriodDays) * 24 * time.Hour)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return SubscriptionDTO{}, err
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	sub, err := qtx.UpsertSubscription(ctx, db.UpsertSubscriptionParams{
		OrganizationID:     in.OrganizationID,
		PlanID:             in.PlanID,
		Status:             in.Status,
		CurrentPeriodStart: now,
		CurrentPeriodEnd:   end,
	})
	if err != nil {
		return SubscriptionDTO{}, mapDBErr(err)
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &in.OrganizationID,
		ActorUserID:    &actor.UserID,
		Action:         "subscription.assigned",
		ResourceType:   "subscription",
		ResourceID:     sub.ID.String(),
		Metadata: map[string]any{
			"plan_id": in.PlanID.String(),
			"status":  in.Status,
		},
	}); err != nil {
		return SubscriptionDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return SubscriptionDTO{}, err
	}
	return SubscriptionDTO{
		ID:                 sub.ID,
		OrganizationID:     sub.OrganizationID,
		PlanID:             sub.PlanID,
		Status:             sub.Status,
		CurrentPeriodStart: sub.CurrentPeriodStart,
		CurrentPeriodEnd:   sub.CurrentPeriodEnd,
	}, nil
}

func (s *Service) GetOrganizationSubscription(ctx context.Context, tc tenancy.TenantContext) (SubscriptionDTO, error) {
	if !tc.HasPermission(tenancy.PermOrgRead) {
		return SubscriptionDTO{}, ErrForbidden
	}
	row, err := s.queries.GetSubscriptionByOrganization(ctx, tc.OrganizationID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return SubscriptionDTO{}, ErrNotFound
		}
		return SubscriptionDTO{}, err
	}
	return SubscriptionDTO{
		ID:                 row.ID,
		OrganizationID:     row.OrganizationID,
		PlanID:             row.PlanID,
		PlanCode:           row.PlanCode,
		PlanName:           row.PlanName,
		MonthlyPrice:       formatMoney(row.MonthlyPrice),
		Currency:           row.Currency,
		MaxEmployees:       row.MaxEmployees,
		Features:           row.Features,
		Status:             row.Status,
		CurrentPeriodStart: row.CurrentPeriodStart,
		CurrentPeriodEnd:   row.CurrentPeriodEnd,
	}, nil
}

func (s *Service) GrantSupportAccess(ctx context.Context, actor tenancy.AuthPrincipal, orgID uuid.UUID, reason string, ttlMinutes int) (SupportAccessGrantDTO, error) {
	if !actor.IsPlatformOperator {
		return SupportAccessGrantDTO{}, ErrForbidden
	}
	reason = strings.TrimSpace(reason)
	if reason == "" || ttlMinutes <= 0 || ttlMinutes > 24*60 {
		return SupportAccessGrantDTO{}, fmt.Errorf("%w: reason and ttl_minutes (1..1440) are required", ErrValidation)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return SupportAccessGrantDTO{}, err
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	g, err := qtx.CreateSupportAccessGrant(ctx, db.CreateSupportAccessGrantParams{
		OrganizationID: orgID,
		OperatorUserID: actor.UserID,
		Reason:         reason,
		ExpiresAt:      time.Now().UTC().Add(time.Duration(ttlMinutes) * time.Minute),
	})
	if err != nil {
		return SupportAccessGrantDTO{}, mapDBErr(err)
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &orgID,
		ActorUserID:    &actor.UserID,
		Action:         "platform.support_access_granted",
		ResourceType:   "support_access_grant",
		ResourceID:     g.ID.String(),
		Metadata: map[string]any{
			"ttl_minutes": ttlMinutes,
			"reason":      reason,
		},
	}); err != nil {
		return SupportAccessGrantDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return SupportAccessGrantDTO{}, err
	}
	return toGrantDTO(g), nil
}

func (s *Service) RevokeSupportAccess(ctx context.Context, actor tenancy.AuthPrincipal, grantID uuid.UUID) (SupportAccessGrantDTO, error) {
	if !actor.IsPlatformOperator {
		return SupportAccessGrantDTO{}, ErrForbidden
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return SupportAccessGrantDTO{}, err
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	g, err := qtx.RevokeSupportAccessGrant(ctx, grantID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return SupportAccessGrantDTO{}, ErrNotFound
		}
		return SupportAccessGrantDTO{}, err
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &g.OrganizationID,
		ActorUserID:    &actor.UserID,
		Action:         "platform.support_access_revoked",
		ResourceType:   "support_access_grant",
		ResourceID:     g.ID.String(),
	}); err != nil {
		return SupportAccessGrantDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return SupportAccessGrantDTO{}, err
	}
	return toGrantDTO(g), nil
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

func toPlanDTO(p db.Plan) PlanDTO {
	return PlanDTO{
		ID:           p.ID,
		Code:         p.Code,
		Name:         p.Name,
		MonthlyPrice: formatMoney(p.MonthlyPrice),
		Currency:     p.Currency,
		MaxEmployees: p.MaxEmployees,
		Features:     p.Features,
		IsActive:     p.IsActive,
	}
}

func toGrantDTO(g db.SupportAccessGrant) SupportAccessGrantDTO {
	var rev *time.Time
	if g.RevokedAt.Valid {
		t := g.RevokedAt.Time
		rev = &t
	}
	return SupportAccessGrantDTO{
		ID:             g.ID,
		OrganizationID: g.OrganizationID,
		OperatorUserID: g.OperatorUserID,
		Reason:         g.Reason,
		ExpiresAt:      g.ExpiresAt,
		RevokedAt:      rev,
		CreatedAt:      g.CreatedAt,
	}
}
