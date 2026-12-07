package employeehttp

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"github.com/khanadnan10/orbit-hr-api/internal/modules/employee"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/tenancy"
	httpx "github.com/khanadnan10/orbit-hr-api/internal/platform/http"
)

type Handler struct {
	svc *employee.Service
}

func NewHandler(svc *employee.Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}

	var req struct {
		UserID             *uuid.UUID `json:"user_id"`
		EmployeeNumber     string     `json:"employee_number"`
		FullName           string     `json:"full_name"`
		WorkEmail          string     `json:"work_email"`
		Phone              string     `json:"phone"`
		JoiningDate        string     `json:"joining_date"`
		DepartmentID       *uuid.UUID `json:"department_id"`
		DesignationID      *uuid.UUID `json:"designation_id"`
		LocationID         *uuid.UUID `json:"location_id"`
		ReportingManagerID *uuid.UUID `json:"reporting_manager_id"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}

	emp, err := h.svc.Create(r.Context(), tc, employee.CreateInput{
		UserID:             req.UserID,
		EmployeeNumber:     req.EmployeeNumber,
		FullName:           req.FullName,
		WorkEmail:          req.WorkEmail,
		Phone:              req.Phone,
		JoiningDate:        req.JoiningDate,
		DepartmentID:       req.DepartmentID,
		DesignationID:      req.DesignationID,
		LocationID:         req.LocationID,
		ReportingManagerID: req.ReportingManagerID,
	})
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"employee": emp})
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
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

	emp, err := h.svc.GetByID(r.Context(), tc, empID)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"employee": emp})
}

func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	emp, err := h.svc.GetMyProfile(r.Context(), tc)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"employee": emp})
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}

	q := r.URL.Query()
	limit, offset := parsePagination(r)

	deptID, ok := parseOptionalUUID(w, r, q.Get("department_id"), "department_id")
	if !ok {
		return
	}
	desigID, ok := parseOptionalUUID(w, r, q.Get("designation_id"), "designation_id")
	if !ok {
		return
	}
	locID, ok := parseOptionalUUID(w, r, q.Get("location_id"), "location_id")
	if !ok {
		return
	}

	items, err := h.svc.List(r.Context(), tc, employee.ListFilter{
		Query:         q.Get("q"),
		Status:        q.Get("status"),
		DepartmentID:  deptID,
		DesignationID: desigID,
		LocationID:    locID,
		Limit:         limit,
		Offset:        offset,
	})
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"employees": items,
		"limit":     limit,
		"offset":    offset,
	})
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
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

	var req struct {
		FullName           *string    `json:"full_name"`
		WorkEmail          *string    `json:"work_email"`
		Phone              *string    `json:"phone"`
		DepartmentID       *uuid.UUID `json:"department_id"`
		ClearDepartment    bool       `json:"clear_department"`
		DesignationID      *uuid.UUID `json:"designation_id"`
		ClearDesignation   bool       `json:"clear_designation"`
		LocationID         *uuid.UUID `json:"location_id"`
		ClearLocation      bool       `json:"clear_location"`
		ReportingManagerID *uuid.UUID `json:"reporting_manager_id"`
		ClearManager       bool       `json:"clear_manager"`
		Reason             string     `json:"reason"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}

	emp, err := h.svc.Update(r.Context(), tc, empID, employee.UpdateInput{
		FullName:           req.FullName,
		WorkEmail:          req.WorkEmail,
		Phone:              req.Phone,
		DepartmentID:       req.DepartmentID,
		ClearDepartment:    req.ClearDepartment,
		DesignationID:      req.DesignationID,
		ClearDesignation:   req.ClearDesignation,
		LocationID:         req.LocationID,
		ClearLocation:      req.ClearLocation,
		ReportingManagerID: req.ReportingManagerID,
		ClearManager:       req.ClearManager,
		Reason:             req.Reason,
	})
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"employee": emp})
}

func (h *Handler) Deactivate(w http.ResponseWriter, r *http.Request) {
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

	var req struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength != 0 {
		if !decodeJSON(w, r, &req) {
			return
		}
	}

	emp, err := h.svc.Deactivate(r.Context(), tc, empID, req.Reason)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"employee": emp})
}

func (h *Handler) History(w http.ResponseWriter, r *http.Request) {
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
	limit, offset := parsePagination(r)
	items, err := h.svc.ListChangeHistory(r.Context(), tc, empID, limit, offset)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"history": items, "limit": limit, "offset": offset})
}

func (h *Handler) Export(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}

	items, err := h.svc.ExportEmployees(r.Context(), tc)
	if err != nil {
		writeErr(w, r, err)
		return
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="employees.csv"`)
	w.WriteHeader(http.StatusOK)

	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"employee_number", "full_name", "work_email", "employment_status", "joining_date"})
	for _, emp := range items {
		_ = cw.Write([]string{
			employee.SanitizeCSVCell(emp.EmployeeNumber),
			employee.SanitizeCSVCell(emp.FullName),
			employee.SanitizeCSVCell(emp.WorkEmail),
			employee.SanitizeCSVCell(emp.EmploymentStatus),
			employee.SanitizeCSVCell(emp.JoiningDate),
		})
	}
	cw.Flush()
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
	case errors.Is(err, employee.ErrForbidden):
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "You do not have permission to perform this action.")
	case errors.Is(err, employee.ErrNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, "EMPLOYEE_NOT_FOUND", "Employee was not found.")
	case errors.Is(err, employee.ErrConflict):
		httpx.WriteError(w, r, http.StatusConflict, "CONFLICT", "Employee number or work email already exists in this organization.")
	case errors.Is(err, employee.ErrValidation):
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	default:
		httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "An unexpected error occurred.")
	}
}
