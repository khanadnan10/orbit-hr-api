package payrollhttp

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"github.com/khanadnan10/orbit-hr-api/internal/modules/payroll"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/tenancy"
	httpx "github.com/khanadnan10/orbit-hr-api/internal/platform/http"
)

type Handler struct {
	svc *payroll.Service
}

func NewHandler(svc *payroll.Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) SetSalaryStructure(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	var req struct {
		EmployeeID       uuid.UUID `json:"employee_id"`
		Currency         string    `json:"currency"`
		BasicAmount      string    `json:"basic_amount"`
		HRAAmount        string    `json:"hra_amount"`
		AllowancesAmount string    `json:"allowances_amount"`
		DeductionsAmount string    `json:"deductions_amount"`
		EffectiveFrom    string    `json:"effective_from"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	sal, err := h.svc.SetSalaryStructure(r.Context(), tc, payroll.SetSalaryInput{
		EmployeeID:       req.EmployeeID,
		Currency:         req.Currency,
		BasicAmount:      req.BasicAmount,
		HRAAmount:        req.HRAAmount,
		AllowancesAmount: req.AllowancesAmount,
		DeductionsAmount: req.DeductionsAmount,
		EffectiveFrom:    req.EffectiveFrom,
	})
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"salary_structure": sal})
}

func (h *Handler) ListEmployeeSalaries(w http.ResponseWriter, r *http.Request) {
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
	items, err := h.svc.ListEmployeeSalaries(r.Context(), tc, empID)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"salary_structures": items})
}

func (h *Handler) CreatePayrollRun(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	var req struct {
		Year  int32 `json:"year"`
		Month int32 `json:"month"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	run, err := h.svc.CreatePayrollRun(r.Context(), tc, req.Year, req.Month)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"payroll_run": run})
}

func (h *Handler) FinalizePayrollRun(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	runID, err := uuid.Parse(r.PathValue("runID"))
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "INVALID_ID", "Invalid payroll run ID.")
		return
	}
	run, err := h.svc.FinalizePayrollRun(r.Context(), tc, runID)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"payroll_run": run})
}

func (h *Handler) ListPayslips(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	q := r.URL.Query()
	empID, ok := parseOptionalUUID(w, r, q.Get("employee_id"), "employee_id")
	if !ok {
		return
	}
	runID, ok := parseOptionalUUID(w, r, q.Get("payroll_run_id"), "payroll_run_id")
	if !ok {
		return
	}
	limit, offset := parsePagination(r)
	items, err := h.svc.ListPayslips(r.Context(), tc, empID, runID, limit, offset)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"payslips": items, "limit": limit, "offset": offset})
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
	case errors.Is(err, payroll.ErrForbidden):
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "You do not have permission to perform this action.")
	case errors.Is(err, payroll.ErrNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, "NOT_FOUND", "Requested resource was not found.")
	case errors.Is(err, payroll.ErrConflict):
		httpx.WriteError(w, r, http.StatusConflict, "CONFLICT", err.Error())
	case errors.Is(err, payroll.ErrValidation):
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	default:
		httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "An unexpected error occurred.")
	}
}
