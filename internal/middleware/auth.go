package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/khanadnan10/orbit-hr-api/internal/modules/tenancy"
	httpx "github.com/khanadnan10/orbit-hr-api/internal/platform/http"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/security"
)

const OrganizationIDHeader = "X-Organization-Id"

// TenantResolver resolves and authorizes an active membership for (userID, orgID).
type TenantResolver interface {
	ResolveTenantContext(ctx context.Context, userID, orgID uuid.UUID) (tenancy.TenantContext, error)
}

// Authenticate verifies the Bearer access token and attaches AuthPrincipal to context.
func Authenticate(jwtMgr *security.JWTManager) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
			if !strings.HasPrefix(authHeader, "Bearer ") {
				httpx.WriteError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "Missing or invalid authorization header.")
				return
			}
			rawToken := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
			claims, err := jwtMgr.Verify(rawToken)
			if err != nil {
				httpx.WriteError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "Invalid or expired access token.")
				return
			}

			ctx := tenancy.WithAuthPrincipal(r.Context(), tenancy.AuthPrincipal{
				UserID:             claims.UserID,
				IsPlatformOperator: claims.IsPlatformOperator,
			})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// RequirePlatformOperator ensures the authenticated principal is a platform operator.
func RequirePlatformOperator(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := tenancy.AuthPrincipalFromContext(r.Context())
		if !ok {
			httpx.WriteError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required.")
			return
		}
		if !p.IsPlatformOperator {
			httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Platform operator privileges required.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireTenant resolves X-Organization-Id against the authenticated user's active membership.
func RequireTenant(resolver TenantResolver) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := tenancy.AuthPrincipalFromContext(r.Context())
			if !ok {
				httpx.WriteError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required.")
				return
			}

			rawOrgID := strings.TrimSpace(r.Header.Get(OrganizationIDHeader))
			if rawOrgID == "" {
				httpx.WriteError(w, r, http.StatusBadRequest, "ORGANIZATION_CONTEXT_REQUIRED", "X-Organization-Id header is required.")
				return
			}
			orgID, err := uuid.Parse(rawOrgID)
			if err != nil {
				httpx.WriteError(w, r, http.StatusBadRequest, "INVALID_ORGANIZATION_ID", "X-Organization-Id must be a valid UUID.")
				return
			}

			tc, err := resolver.ResolveTenantContext(r.Context(), p.UserID, orgID)
			if err != nil {
				httpx.WriteError(w, r, http.StatusForbidden, "FORBIDDEN", "Access to this organization is denied.")
				return
			}

			next.ServeHTTP(w, r.WithContext(tenancy.WithTenantContext(r.Context(), tc)))
		})
	}
}
