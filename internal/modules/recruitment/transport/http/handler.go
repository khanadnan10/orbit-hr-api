package recruitmenthttp

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"github.com/khanadnan10/orbit-hr-api/internal/modules/recruitment"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/tenancy"
	httpx "github.com/khanadnan10/orbit-hr-api/internal/platform/http"
)

type Handler struct {
	svc *recruitment.Service
}

func NewHandler(svc *recruitment.Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) CreateJob(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	var req struct {
		Title          string     `json:"title"`
		DepartmentID   *uuid.UUID `json:"department_id"`
		LocationID     *uuid.UUID `json:"location_id"`
		EmploymentType string     `json:"employment_type"`
		Status         string     `json:"status"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	job, err := h.svc.CreateJob(r.Context(), tc, recruitment.CreateJobInput{
		Title:          req.Title,
		DepartmentID:   req.DepartmentID,
		LocationID:     req.LocationID,
		EmploymentType: req.EmploymentType,
		Status:         req.Status,
	})
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"job_posting": job})
}

func (h *Handler) ListJobs(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	limit, offset := parsePagination(r)
	items, err := h.svc.ListJobs(r.Context(), tc, r.URL.Query().Get("status"), limit, offset)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"job_postings": items, "limit": limit, "offset": offset})
}

func (h *Handler) AddCandidate(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	var req struct {
		JobPostingID uuid.UUID `json:"job_posting_id"`
		FullName     string    `json:"full_name"`
		Email        string    `json:"email"`
		Phone        string    `json:"phone"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	c, err := h.svc.AddCandidate(r.Context(), tc, recruitment.AddCandidateInput{
		JobPostingID: req.JobPostingID,
		FullName:     req.FullName,
		Email:        req.Email,
		Phone:        req.Phone,
	})
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"candidate": c})
}

func (h *Handler) ListCandidates(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	var jobID *uuid.UUID
	if raw := r.URL.Query().Get("job_posting_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "INVALID_QUERY_PARAM", "job_posting_id must be a valid UUID.")
			return
		}
		jobID = &id
	}
	limit, offset := parsePagination(r)
	items, err := h.svc.ListCandidates(r.Context(), tc, jobID, r.URL.Query().Get("stage"), limit, offset)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"candidates": items, "limit": limit, "offset": offset})
}

func (h *Handler) UpdateStage(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	candID, err := uuid.Parse(r.PathValue("candidateID"))
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "INVALID_ID", "Invalid candidate ID.")
		return
	}
	var req struct {
		Stage string `json:"stage"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	c, err := h.svc.UpdateStage(r.Context(), tc, candID, req.Stage)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"candidate": c})
}

func (h *Handler) Hire(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	candID, err := uuid.Parse(r.PathValue("candidateID"))
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "INVALID_ID", "Invalid candidate ID.")
		return
	}
	var req struct {
		EmployeeNumber string `json:"employee_number"`
		WorkEmail      string `json:"work_email"`
		JoiningDate    string `json:"joining_date"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	c, err := h.svc.Hire(r.Context(), tc, candID, req.EmployeeNumber, req.WorkEmail, req.JoiningDate)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"candidate": c})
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
	case errors.Is(err, recruitment.ErrForbidden):
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "You do not have permission to perform this action.")
	case errors.Is(err, recruitment.ErrNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, "NOT_FOUND", "Requested resource was not found.")
	case errors.Is(err, recruitment.ErrConflict):
		httpx.WriteError(w, r, http.StatusConflict, "CONFLICT", err.Error())
	case errors.Is(err, recruitment.ErrValidation):
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	default:
		httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "An unexpected error occurred.")
	}
}
