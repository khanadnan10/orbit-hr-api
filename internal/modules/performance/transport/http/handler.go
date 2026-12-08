package performancehttp

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"github.com/khanadnan10/orbit-hr-api/internal/modules/performance"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/tenancy"
	httpx "github.com/khanadnan10/orbit-hr-api/internal/platform/http"
)

type Handler struct {
	svc *performance.Service
}

func NewHandler(svc *performance.Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) CreateCycle(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	var req struct {
		Name      string `json:"name"`
		StartDate string `json:"start_date"`
		EndDate   string `json:"end_date"`
		Status    string `json:"status"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	c, err := h.svc.CreateCycle(r.Context(), tc, req.Name, req.StartDate, req.EndDate, req.Status)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"review_cycle": c})
}

func (h *Handler) ListCycles(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	limit, offset := parsePagination(r)
	items, err := h.svc.ListCycles(r.Context(), tc, limit, offset)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"review_cycles": items, "limit": limit, "offset": offset})
}

func (h *Handler) CreateGoal(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	var req struct {
		ReviewCycleID uuid.UUID `json:"review_cycle_id"`
		EmployeeID    uuid.UUID `json:"employee_id"`
		Title         string    `json:"title"`
		Description   string    `json:"description"`
		WeightPercent int32     `json:"weight_percent"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	g, err := h.svc.CreateGoal(r.Context(), tc, performance.CreateGoalInput{
		ReviewCycleID: req.ReviewCycleID,
		EmployeeID:    req.EmployeeID,
		Title:         req.Title,
		Description:   req.Description,
		WeightPercent: req.WeightPercent,
	})
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"goal": g})
}

func (h *Handler) UpdateGoal(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	goalID, err := uuid.Parse(r.PathValue("goalID"))
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "INVALID_ID", "Invalid goal ID.")
		return
	}
	var req struct {
		ProgressPercent int32  `json:"progress_percent"`
		Status          string `json:"status"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	g, err := h.svc.UpdateGoalProgress(r.Context(), tc, goalID, req.ProgressPercent, req.Status)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"goal": g})
}

func (h *Handler) ListGoals(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	empID, ok := parseOptionalUUID(w, r, r.URL.Query().Get("employee_id"), "employee_id")
	if !ok {
		return
	}
	cycleID, ok := parseOptionalUUID(w, r, r.URL.Query().Get("review_cycle_id"), "review_cycle_id")
	if !ok {
		return
	}
	limit, offset := parsePagination(r)
	items, err := h.svc.ListGoals(r.Context(), tc, empID, cycleID, limit, offset)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"goals": items, "limit": limit, "offset": offset})
}

func (h *Handler) SubmitSelfReview(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	var req struct {
		ReviewCycleID uuid.UUID `json:"review_cycle_id"`
		EmployeeID    uuid.UUID `json:"employee_id"`
		SelfRating    int32     `json:"self_rating"`
		SelfComment   string    `json:"self_comment"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	rev, err := h.svc.SubmitSelfReview(r.Context(), tc, req.ReviewCycleID, req.EmployeeID, req.SelfRating, req.SelfComment)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"performance_review": rev})
}

func (h *Handler) SubmitManagerReview(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	var req struct {
		ReviewCycleID  uuid.UUID `json:"review_cycle_id"`
		EmployeeID     uuid.UUID `json:"employee_id"`
		ManagerRating  int32     `json:"manager_rating"`
		ManagerComment string    `json:"manager_comment"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	rev, err := h.svc.SubmitManagerReview(r.Context(), tc, req.ReviewCycleID, req.EmployeeID, req.ManagerRating, req.ManagerComment)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"performance_review": rev})
}

func (h *Handler) ListReviews(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	empID, ok := parseOptionalUUID(w, r, r.URL.Query().Get("employee_id"), "employee_id")
	if !ok {
		return
	}
	cycleID, ok := parseOptionalUUID(w, r, r.URL.Query().Get("review_cycle_id"), "review_cycle_id")
	if !ok {
		return
	}
	limit, offset := parsePagination(r)
	items, err := h.svc.ListReviews(r.Context(), tc, empID, cycleID, limit, offset)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"performance_reviews": items, "limit": limit, "offset": offset})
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

func parseOptionalUUID(w http.ResponseWriter, r *http.Request, raw, name string) (*uuid.UUID, bool) {
	if raw == "" {
		return nil, true
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "INVALID_QUERY_PARAM", name+" must be a valid UUID.")
		return nil, false
	}
	return &id, true
}

func parsePagination(r *http.Request) (int32, int32) {
	limit := int32(20)
	offset := int32(0)
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 100 {
			limit = int32(n)
		}
	}
	if v := r.URL.Query().Get("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			offset = int32(n)
		}
	}
	return limit, offset
}

func writeErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, performance.ErrForbidden):
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "You do not have permission to perform this action.")
	case errors.Is(err, performance.ErrNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, "NOT_FOUND", "Requested resource was not found.")
	case errors.Is(err, performance.ErrConflict):
		httpx.WriteError(w, r, http.StatusConflict, "CONFLICT", err.Error())
	case errors.Is(err, performance.ErrValidation):
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	default:
		httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "An unexpected error occurred.")
	}
}
