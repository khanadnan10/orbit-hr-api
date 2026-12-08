package identityhttp

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/khanadnan10/orbit-hr-api/generated/db"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/audit"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/identity"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/tenancy"
	httpx "github.com/khanadnan10/orbit-hr-api/internal/platform/http"
)

// Handler exposes HTTP endpoints for identity, memberships, and organizations.
type Handler struct {
	svc   *identity.Service
	audit *audit.Recorder
	pool  *pgxpool.Pool
}

func NewHandler(svc *identity.Service, auditRecorder *audit.Recorder, pool *pgxpool.Pool) *Handler {
	return &Handler{svc: svc, audit: auditRecorder, pool: pool}
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}

	pair, user, err := h.svc.Login(r.Context(), req.Email, req.Password)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"tokens": pair,
		"user":   user,
	})
}

func (h *Handler) Refresh(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}

	pair, err := h.svc.Refresh(r.Context(), req.RefreshToken)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"tokens": pair})
}

func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}

	if err := h.svc.Logout(r.Context(), req.RefreshToken); err != nil {
		writeServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) RequestPasswordReset(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := h.svc.RequestPasswordReset(r.Context(), req.Email); err != nil {
		writeServiceError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, map[string]string{
		"message": "If an active account exists for that email, a password reset link has been sent.",
	})
}

func (h *Handler) ConfirmPasswordReset(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token       string `json:"token"`
		NewPassword string `json:"new_password"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := h.svc.ConfirmPasswordReset(r.Context(), req.Token, req.NewPassword); err != nil {
		writeServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) AcceptInvitation(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}

	mem, err := h.svc.AcceptInvitation(r.Context(), req.Token, req.Password)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"membership": mem})
}

func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	p, ok := tenancy.AuthPrincipalFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required.")
		return
	}

	user, mems, err := h.svc.GetMe(r.Context(), p.UserID)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"user":        user,
		"memberships": mems,
	})
}

func (h *Handler) ProvisionOrganization(w http.ResponseWriter, r *http.Request) {
	p, ok := tenancy.AuthPrincipalFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required.")
		return
	}

	var req struct {
		Name          string `json:"name"`
		Slug          string `json:"slug"`
		Timezone      string `json:"timezone"`
		Locale        string `json:"locale"`
		OwnerEmail    string `json:"owner_email"`
		OwnerFullName string `json:"owner_full_name"`
		OwnerPassword string `json:"owner_password"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}

	res, err := h.svc.ProvisionOrganization(r.Context(), p, identity.ProvisionOrganizationInput{
		Name:          req.Name,
		Slug:          req.Slug,
		Timezone:      req.Timezone,
		Locale:        req.Locale,
		OwnerEmail:    req.OwnerEmail,
		OwnerFullName: req.OwnerFullName,
		OwnerPassword: req.OwnerPassword,
	})
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, res)
}

func (h *Handler) UpdateOrganizationStatus(w http.ResponseWriter, r *http.Request) {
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
		Status string `json:"status"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}

	org, err := h.svc.UpdateOrganizationStatus(r.Context(), p, orgID, req.Status)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"organization": org})
}

func (h *Handler) GetOrganization(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}

	org, err := h.svc.GetOrganization(r.Context(), tc)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"organization": org})
}

func (h *Handler) ListMemberships(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}

	limit, offset := parsePagination(r)
	mems, err := h.svc.ListMemberships(r.Context(), tc, limit, offset)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"memberships": mems,
		"limit":       limit,
		"offset":      offset,
	})
}

func (h *Handler) InviteMember(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}

	var req struct {
		Email    string `json:"email"`
		FullName string `json:"full_name"`
		Role     string `json:"role"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}

	res, err := h.svc.InviteMember(r.Context(), tc, identity.InviteMemberInput{
		Email:    req.Email,
		FullName: req.FullName,
		Role:     req.Role,
	})
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, res)
}

func (h *Handler) UpdateMembership(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}

	membershipID, err := uuid.Parse(r.PathValue("membershipID"))
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "INVALID_ID", "Invalid membership ID.")
		return
	}

	var req struct {
		Role   string `json:"role"`
		Status string `json:"status"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}

	mem, err := h.svc.UpdateMembership(r.Context(), tc, membershipID, req.Role, req.Status)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"membership": mem})
}

func (h *Handler) ListAuditLogs(w http.ResponseWriter, r *http.Request) {
	tc, ok := tenancy.FromContext(r.Context())
	if !ok {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Tenant context required.")
		return
	}
	if !tc.HasPermission(tenancy.PermAuditRead) {
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Insufficient permissions.")
		return
	}

	limit, offset := parsePagination(r)
	rows, err := h.audit.ListByOrganization(r.Context(), db.New(h.pool), tc.OrganizationID, limit, offset)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "Failed to load audit logs.")
		return
	}

	type auditDTO struct {
		ID           uuid.UUID       `json:"id"`
		Action       string          `json:"action"`
		ResourceType string          `json:"resource_type"`
		ResourceID   string          `json:"resource_id"`
		RequestID    string          `json:"request_id,omitempty"`
		Metadata     json.RawMessage `json:"metadata"`
		CreatedAt    any             `json:"created_at"`
	}

	items := make([]auditDTO, 0, len(rows))
	for _, row := range rows {
		items = append(items, auditDTO{
			ID:           row.ID,
			Action:       row.Action,
			ResourceType: row.ResourceType,
			ResourceID:   row.ResourceID,
			RequestID:    row.RequestID,
			Metadata:     row.Metadata,
			CreatedAt:    row.CreatedAt,
		})
	}

	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"audit_logs": items,
		"limit":      limit,
		"offset":     offset,
	})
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

func writeServiceError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, identity.ErrInvalidCredentials):
		httpx.WriteError(w, r, http.StatusUnauthorized, "INVALID_CREDENTIALS", "Invalid email or password.")
	case errors.Is(err, identity.ErrAccountInactive):
		httpx.WriteError(w, r, http.StatusForbidden, "ACCOUNT_INACTIVE", "Account is not active.")
	case errors.Is(err, identity.ErrInvalidToken):
		httpx.WriteError(w, r, http.StatusUnauthorized, "INVALID_TOKEN", "Token is invalid or expired.")
	case errors.Is(err, identity.ErrTokenReused):
		httpx.WriteError(w, r, http.StatusUnauthorized, "TOKEN_REUSE_DETECTED", "Refresh token reuse detected; session revoked.")
	case errors.Is(err, identity.ErrForbidden):
		httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "You do not have permission to perform this action.")
	case errors.Is(err, identity.ErrOrgSuspended):
		httpx.WriteError(w, r, http.StatusForbidden, "ORGANIZATION_SUSPENDED", "Organization is not active.")
	case errors.Is(err, identity.ErrNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, "NOT_FOUND", "Requested resource was not found.")
	case errors.Is(err, identity.ErrConflict):
		httpx.WriteError(w, r, http.StatusConflict, "CONFLICT", "Resource already exists.")
	case errors.Is(err, identity.ErrValidation):
		httpx.WriteError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	default:
		httpx.WriteError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "An unexpected error occurred.")
	}
}
