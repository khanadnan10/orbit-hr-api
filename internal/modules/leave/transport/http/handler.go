package leavehttp

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/khanadnan10/orbit-hr-api/internal/modules/leave"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/tenancy"
	httpx "github.com/khanadnan10/orbit-hr-api/internal/platform/http"
)

type Handler struct {
	svc *leave.Service
}

func NewHandler(svc *leave.Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) CreateLeaveType(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	var req struct {
		Code                 string `json:"code"`
		Name                 string `json:"name"`
		IsPaid               bool   `json:"is_paid"`
		AllowHalfDay         bool   `json:"allow_half_day"`
		AllowNegativeBalance bool   `json:"allow_negative_balance"`
		MaxDaysPerYear       string `json:"max_days_per_year"`
		ExcludeWeekends      bool   `json:"exclude_weekends"`
		ExcludeHolidays      bool   `json:"exclude_holidays"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	lt, err := h.svc.CreateLeaveType(r.Context(), tc, leave.CreateLeaveTypeInput{
		Code:                 req.Code,
		Name:                 req.Name,
		IsPaid:               req.IsPaid,
		AllowHalfDay:         req.AllowHalfDay,
		AllowNegativeBalance: req.AllowNegativeBalance,
		MaxDaysPerYear:       req.MaxDaysPerYear,
		ExcludeWeekends:      req.ExcludeWeekends,
		ExcludeHolidays:      req.ExcludeHolidays,
	})
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"leave_type": lt})
}

func (h *Handler) ListLeaveTypes(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	limit, offset := parsePagination(r)
	items, err := h.svc.ListLeaveTypes(r.Context(), tc, limit, offset)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"leave_types": items, "limit": limit, "offset": offset})
}

func (h *Handler) CreateHoliday(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	var req struct {
		LocationID  *uuid.UUID `json:"location_id"`
		HolidayDate string     `json:"holiday_date"`
		Name        string     `json:"name"`
		IsOptional  bool       `json:"is_optional"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	hol, err := h.svc.CreateHoliday(r.Context(), tc, leave.CreateHolidayInput{
		LocationID:  req.LocationID,
		HolidayDate: req.HolidayDate,
		Name:        req.Name,
		IsOptional:  req.IsOptional,
	})
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"holiday": hol})
}

func (h *Handler) ListHolidays(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	q := r.URL.Query()
	year := strconv.Itoa(time.Now().UTC().Year())
	from := q.Get("from")
	if from == "" {
		from = year + "-01-01"
	}
	to := q.Get("to")
	if to == "" {
		to = year + "-12-31"
	}
	items, err := h.svc.ListHolidays(r.Context(), tc, from, to)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"holidays": items})
}

func (h *Handler) GrantBalance(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	var req struct {
		EmployeeID  uuid.UUID `json:"employee_id"`
		LeaveTypeID uuid.UUID `json:"leave_type_id"`
		Year        int32     `json:"year"`
		Days        string    `json:"days"`
		Reason      string    `json:"reason"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	bal, err := h.svc.GrantBalance(r.Context(), tc, leave.GrantBalanceInput{
		EmployeeID:  req.EmployeeID,
		LeaveTypeID: req.LeaveTypeID,
		Year:        req.Year,
		Days:        req.Days,
		Reason:      req.Reason,
	})
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"balance": bal})
}

func (h *Handler) ListEmployeeBalances(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	empID, err := uuid.Parse(r.PathValue("employeeID"))
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "INVALID_ID", "Invalid employee ID.")
		return
	}
	year := int32(time.Now().UTC().Year())
	if v := r.URL.Query().Get("year"); v != "" {
		if y, err := strconv.Atoi(v); err == nil {
			year = int32(y)
		}
	}
	items, err := h.svc.ListBalances(r.Context(), tc, empID, year)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"balances": items, "year": year})
}

func (h *Handler) SubmitRequest(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	var req struct {
		EmployeeID  uuid.UUID `json:"employee_id"`
		LeaveTypeID uuid.UUID `json:"leave_type_id"`
		StartDate   string    `json:"start_date"`
		EndDate     string    `json:"end_date"`
		IsHalfDay   bool      `json:"is_half_day"`
		Reason      string    `json:"reason"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}

	out, err := h.svc.SubmitRequest(r.Context(), tc, leave.SubmitRequestInput{
		EmployeeID:     req.EmployeeID,
		LeaveTypeID:    req.LeaveTypeID,
		StartDate:      req.StartDate,
		EndDate:        req.EndDate,
		IsHalfDay:      req.IsHalfDay,
		Reason:         req.Reason,
		IdempotencyKey: r.Header.Get("Idempotency-Key"),
	})
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"leave_request": out})
}

func (h *Handler) ListRequests(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	limit, offset := parsePagination(r)
	var empID *uuid.UUID
	if raw := r.URL.Query().Get("employee_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "INVALID_QUERY_PARAM", "employee_id must be a valid UUID.")
			return
		}
		empID = &id
	}
	items, err := h.svc.ListRequests(r.Context(), tc, empID, r.URL.Query().Get("status"), limit, offset)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"leave_requests": items, "limit": limit, "offset": offset})
}

func (h *Handler) ApproveRequest(w http.ResponseWriter, r *http.Request) {
	h.decide(w, r, "approved")
}

func (h *Handler) RejectRequest(w http.ResponseWriter, r *http.Request) {
	h.decide(w, r, "rejected")
}

func (h *Handler) CancelRequest(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	reqID, err := uuid.Parse(r.PathValue("requestID"))
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "INVALID_ID", "Invalid leave request ID.")
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength != 0 {
		if !decodeJSON(w, r, &req) {
			return
		}
	}
	out, err := h.svc.CancelRequest(r.Context(), tc, reqID, req.Reason)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"leave_request": out})
}

func (h *Handler) decide(w http.ResponseWriter, r *http.Request, decision string) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	reqID, err := uuid.Parse(r.PathValue("requestID"))
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "INVALID_ID", "Invalid leave request ID.")
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength != 0 {
		if !decodeJSON(w, r, &req) {
			return
		}
	}
	out, err := h.svc.DecideRequest(r.Context(), tc, reqID, decision, req.Reason)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"leave_request": out})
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
	case errors.Is(err, leave.ErrForbidden):
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "You do not have permission to perform this action.")
	case errors.Is(err, leave.ErrNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, "LEAVE_REQUEST_NOT_FOUND", "Leave request was not found.")
	case errors.Is(err, leave.ErrInsufficientBalance):
		httpx.WriteError(w, r, http.StatusUnprocessableEntity, "INSUFFICIENT_LEAVE_BALANCE", "Insufficient leave balance.")
	case errors.Is(err, leave.ErrConflict):
		httpx.WriteError(w, r, http.StatusConflict, "CONFLICT", err.Error())
	case errors.Is(err, leave.ErrValidation):
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	default:
		httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "An unexpected error occurred.")
	}
}
