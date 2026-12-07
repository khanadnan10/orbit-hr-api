package platformhttp

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/khanadnan10/orbit-hr-api/internal/modules/platform"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/tenancy"
	httpx "github.com/khanadnan10/orbit-hr-api/internal/platform/http"
)

type Handler struct {
	svc *platform.Service
}

func NewHandler(svc *platform.Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) CreatePlan(w http.ResponseWriter, r *http.Request) {
	p, ok := tenancy.AuthPrincipalFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required.")
		return
	}
	var req struct {
		Code         string          `json:"code"`
		Name         string          `json:"name"`
		MonthlyPrice string          `json:"monthly_price"`
		Currency     string          `json:"currency"`
		MaxEmployees int32           `json:"max_employees"`
		Features     map[string]bool `json:"features"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	out, err := h.svc.CreatePlan(r.Context(), p, platform.CreatePlanInput{
		Code:         req.Code,
		Name:         req.Name,
		MonthlyPrice: req.MonthlyPrice,
		Currency:     req.Currency,
		MaxEmployees: req.MaxEmployees,
		Features:     req.Features,
	})
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"plan": out})
}

func (h *Handler) ListPlans(w http.ResponseWriter, r *http.Request) {
	p, ok := tenancy.AuthPrincipalFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required.")
		return
	}
	items, err := h.svc.ListPlans(r.Context(), p)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plans": items})
}

func (h *Handler) AssignSubscription(w http.ResponseWriter, r *http.Request) {
	p, ok := tenancy.AuthPrincipalFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required.")
		return
	}
	orgID, err := uuid.Parse(r.PathValue("organizationID"))
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "INVALID_ID", "Invalid organization ID.")
		return
	}
	var req struct {
		PlanID     uuid.UUID `json:"plan_id"`
		Status     string    `json:"status"`
		PeriodDays int       `json:"period_days"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	sub, err := h.svc.AssignSubscription(r.Context(), p, platform.AssignSubscriptionInput{
		OrganizationID: orgID,
		PlanID:         req.PlanID,
		Status:         req.Status,
		PeriodDays:     req.PeriodDays,
	})
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"subscription": sub})
}

func (h *Handler) GetOrganizationSubscription(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	sub, err := h.svc.GetOrganizationSubscription(r.Context(), tc)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"subscription": sub})
}

func (h *Handler) GrantSupportAccess(w http.ResponseWriter, r *http.Request) {
	p, ok := tenancy.AuthPrincipalFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required.")
		return
	}
	orgID, err := uuid.Parse(r.PathValue("organizationID"))
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "INVALID_ID", "Invalid organization ID.")
		return
	}
	var req struct {
		Reason     string `json:"reason"`
		TTLMinutes int    `json:"ttl_minutes"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	grant, err := h.svc.GrantSupportAccess(r.Context(), p, orgID, req.Reason, req.TTLMinutes)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"support_access_grant": grant})
}

func (h *Handler) RevokeSupportAccess(w http.ResponseWriter, r *http.Request) {
	p, ok := tenancy.AuthPrincipalFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required.")
		return
	}
	grantID, err := uuid.Parse(r.PathValue("grantID"))
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "INVALID_ID", "Invalid grant ID.")
		return
	}
	grant, err := h.svc.RevokeSupportAccess(r.Context(), p, grantID)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"support_access_grant": grant})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "INVALID_JSON", "Malformed or invalid JSON request body.")
		return false
	}
	return true
}

func writeErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, platform.ErrForbidden):
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "You do not have permission to perform this action.")
	case errors.Is(err, platform.ErrNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, "NOT_FOUND", "Requested resource was not found.")
	case errors.Is(err, platform.ErrConflict):
		httpx.WriteError(w, r, http.StatusConflict, "CONFLICT", "Resource already exists.")
	case errors.Is(err, platform.ErrValidation):
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	default:
		httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "An unexpected error occurred.")
	}
}
