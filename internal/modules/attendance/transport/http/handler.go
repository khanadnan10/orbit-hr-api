package attendancehttp

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/khanadnan10/orbit-hr-api/internal/modules/attendance"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/tenancy"
	httpx "github.com/khanadnan10/orbit-hr-api/internal/platform/http"
)

type Handler struct {
	svc *attendance.Service
}

func NewHandler(svc *attendance.Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) RecordEvent(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	var req struct {
		EmployeeID uuid.UUID  `json:"employee_id"`
		EventType  string     `json:"event_type"`
		OccurredAt *time.Time `json:"occurred_at"`
		Source     string     `json:"source"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	ev, err := h.svc.RecordEvent(r.Context(), tc, attendance.RecordEventInput{
		EmployeeID:     req.EmployeeID,
		EventType:      req.EventType,
		OccurredAt:     req.OccurredAt,
		Source:         req.Source,
		IdempotencyKey: r.Header.Get("Idempotency-Key"),
	})
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"attendance_event": ev})
}

func (h *Handler) ListDays(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	q := r.URL.Query()
	var empID *uuid.UUID
	if raw := q.Get("employee_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "INVALID_QUERY_PARAM", "employee_id must be a valid UUID.")
			return
		}
		empID = &id
	}
	now := time.Now().UTC()
	from := q.Get("from")
	if from == "" {
		from = now.AddDate(0, -1, 0).Format("2006-01-02")
	}
	to := q.Get("to")
	if to == "" {
		to = now.Format("2006-01-02")
	}
	limit, offset := parsePagination(r)
	days, err := h.svc.ListDays(r.Context(), tc, empID, from, to, limit, offset)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"attendance_days": days, "limit": limit, "offset": offset})
}

func (h *Handler) RequestCorrection(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	var req struct {
		EmployeeID          uuid.UUID  `json:"employee_id"`
		AttendanceDate      string     `json:"attendance_date"`
		RequestedCheckInAt  *time.Time `json:"requested_check_in_at"`
		RequestedCheckOutAt *time.Time `json:"requested_check_out_at"`
		Reason              string     `json:"reason"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	corr, err := h.svc.RequestCorrection(r.Context(), tc, attendance.RequestCorrectionInput{
		EmployeeID:          req.EmployeeID,
		AttendanceDate:      req.AttendanceDate,
		RequestedCheckInAt:  req.RequestedCheckInAt,
		RequestedCheckOutAt: req.RequestedCheckOutAt,
		Reason:              req.Reason,
	})
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"attendance_correction": corr})
}

func (h *Handler) ListCorrections(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	q := r.URL.Query()
	var empID *uuid.UUID
	if raw := q.Get("employee_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "INVALID_QUERY_PARAM", "employee_id must be a valid UUID.")
			return
		}
		empID = &id
	}
	limit, offset := parsePagination(r)
	items, err := h.svc.ListCorrections(r.Context(), tc, empID, q.Get("status"), limit, offset)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"attendance_corrections": items, "limit": limit, "offset": offset})
}

func (h *Handler) ApproveCorrection(w http.ResponseWriter, r *http.Request) {
	h.decide(w, r, "approved")
}

func (h *Handler) RejectCorrection(w http.ResponseWriter, r *http.Request) {
	h.decide(w, r, "rejected")
}

func (h *Handler) decide(w http.ResponseWriter, r *http.Request, decision string) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	corrID, err := uuid.Parse(r.PathValue("correctionID"))
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "INVALID_ID", "Invalid correction ID.")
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
	corr, err := h.svc.DecideCorrection(r.Context(), tc, corrID, decision, req.Reason)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"attendance_correction": corr})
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
	case errors.Is(err, attendance.ErrForbidden):
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "You do not have permission to perform this action.")
	case errors.Is(err, attendance.ErrNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, "CORRECTION_NOT_FOUND", "Attendance correction was not found.")
	case errors.Is(err, attendance.ErrConflict):
		httpx.WriteError(w, r, http.StatusConflict, "CONFLICT", err.Error())
	case errors.Is(err, attendance.ErrValidation):
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	default:
		httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "An unexpected error occurred.")
	}
}
