package expensehttp

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"github.com/khanadnan10/orbit-hr-api/internal/modules/expense"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/tenancy"
	httpx "github.com/khanadnan10/orbit-hr-api/internal/platform/http"
)

type Handler struct {
	svc *expense.Service
}

func NewHandler(svc *expense.Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) Submit(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	var req struct {
		EmployeeID        uuid.UUID  `json:"employee_id"`
		Category          string     `json:"category"`
		Amount            string     `json:"amount"`
		Currency          string     `json:"currency"`
		ExpenseDate       string     `json:"expense_date"`
		Description       string     `json:"description"`
		ReceiptDocumentID *uuid.UUID `json:"receipt_document_id"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}

	claim, err := h.svc.Submit(r.Context(), tc, expense.SubmitInput{
		EmployeeID:        req.EmployeeID,
		Category:          req.Category,
		Amount:            req.Amount,
		Currency:          req.Currency,
		ExpenseDate:       req.ExpenseDate,
		Description:       req.Description,
		ReceiptDocumentID: req.ReceiptDocumentID,
		IdempotencyKey:    r.Header.Get("Idempotency-Key"),
	})
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"expense_claim": claim})
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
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
	items, err := h.svc.List(r.Context(), tc, empID, q.Get("status"), limit, offset)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"expense_claims": items, "limit": limit, "offset": offset})
}

func (h *Handler) Approve(w http.ResponseWriter, r *http.Request)   { h.decide(w, r, "approved") }
func (h *Handler) Reject(w http.ResponseWriter, r *http.Request)    { h.decide(w, r, "rejected") }
func (h *Handler) Reimburse(w http.ResponseWriter, r *http.Request) { h.decide(w, r, "reimbursed") }

func (h *Handler) decide(w http.ResponseWriter, r *http.Request, decision string) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	claimID, err := uuid.Parse(r.PathValue("claimID"))
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "INVALID_ID", "Invalid expense claim ID.")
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
	claim, err := h.svc.Decide(r.Context(), tc, claimID, decision, req.Reason)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"expense_claim": claim})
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
	case errors.Is(err, expense.ErrForbidden):
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "You do not have permission to perform this action.")
	case errors.Is(err, expense.ErrNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, "EXPENSE_CLAIM_NOT_FOUND", "Expense claim was not found.")
	case errors.Is(err, expense.ErrConflict):
		httpx.WriteError(w, r, http.StatusConflict, "CONFLICT", err.Error())
	case errors.Is(err, expense.ErrValidation):
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	default:
		httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "An unexpected error occurred.")
	}
}
