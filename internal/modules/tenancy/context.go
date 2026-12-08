package tenancy

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

type Role string

const (
	RoleOrgOwner Role = "org_owner"
	RoleHRAdmin  Role = "hr_admin"
	RoleManager  Role = "manager"
	RoleEmployee Role = "employee"
)

type Permission string

const (
	PermOrgRead           Permission = "org:read"
	PermOrgUpdate         Permission = "org:update"
	PermMembershipRead    Permission = "membership:read"
	PermMembershipInvite  Permission = "membership:invite"
	PermMembershipManage  Permission = "membership:manage"
	PermAuditRead         Permission = "audit:read"
	PermEmployeeRead      Permission = "employee:read"
	PermEmployeeWrite     Permission = "employee:write"
	PermLeaveRead         Permission = "leave:read"
	PermLeaveApply        Permission = "leave:apply"
	PermLeaveApprove      Permission = "leave:approve"
	PermLeaveManage       Permission = "leave:manage"
	PermAttendanceRead    Permission = "attendance:read"
	PermAttendanceWrite   Permission = "attendance:write"
	PermAttendanceApprove Permission = "attendance:approve"
	PermDocumentRead      Permission = "document:read"
	PermDocumentWrite     Permission = "document:write"
	PermExpenseRead       Permission = "expense:read"
	PermExpenseSubmit     Permission = "expense:submit"
	PermExpenseApprove    Permission = "expense:approve"
	PermPerformanceRead   Permission = "performance:read"
	PermPerformanceWrite  Permission = "performance:write"
	PermPerformanceManage Permission = "performance:manage"
	PermPayrollRead       Permission = "payroll:read"
	PermPayrollManage     Permission = "payroll:manage"
	PermRecruitmentRead   Permission = "recruitment:read"
	PermRecruitmentManage Permission = "recruitment:manage"
)

var (
	ErrUnauthenticated     = errors.New("authentication required")
	ErrForbidden           = errors.New("forbidden")
	ErrTenantContextNeeded = errors.New("organization context required")
)

var rolePermissions = map[Role]map[Permission]struct{}{
	RoleOrgOwner: {
		PermOrgRead:           {},
		PermOrgUpdate:         {},
		PermMembershipRead:    {},
		PermMembershipInvite:  {},
		PermMembershipManage:  {},
		PermAuditRead:         {},
		PermEmployeeRead:      {},
		PermEmployeeWrite:     {},
		PermLeaveRead:         {},
		PermLeaveApply:        {},
		PermLeaveApprove:      {},
		PermLeaveManage:       {},
		PermAttendanceRead:    {},
		PermAttendanceWrite:   {},
		PermAttendanceApprove: {},
		PermDocumentRead:      {},
		PermDocumentWrite:     {},
		PermExpenseRead:       {},
		PermExpenseSubmit:     {},
		PermExpenseApprove:    {},
		PermPerformanceRead:   {},
		PermPerformanceWrite:  {},
		PermPerformanceManage: {},
		PermPayrollRead:       {},
		PermPayrollManage:     {},
		PermRecruitmentRead:   {},
		PermRecruitmentManage: {},
	},
	RoleHRAdmin: {
		PermOrgRead:           {},
		PermMembershipRead:    {},
		PermMembershipInvite:  {},
		PermAuditRead:         {},
		PermEmployeeRead:      {},
		PermEmployeeWrite:     {},
		PermLeaveRead:         {},
		PermLeaveApply:        {},
		PermLeaveApprove:      {},
		PermLeaveManage:       {},
		PermAttendanceRead:    {},
		PermAttendanceWrite:   {},
		PermAttendanceApprove: {},
		PermDocumentRead:      {},
		PermDocumentWrite:     {},
		PermExpenseRead:       {},
		PermExpenseSubmit:     {},
		PermExpenseApprove:    {},
		PermPerformanceRead:   {},
		PermPerformanceWrite:  {},
		PermPerformanceManage: {},
		PermPayrollRead:       {},
		PermPayrollManage:     {},
		PermRecruitmentRead:   {},
		PermRecruitmentManage: {},
	},
	RoleManager: {
		PermOrgRead:           {},
		PermEmployeeRead:      {},
		PermLeaveRead:         {},
		PermLeaveApply:        {},
		PermLeaveApprove:      {},
		PermAttendanceRead:    {},
		PermAttendanceWrite:   {},
		PermAttendanceApprove: {},
		PermDocumentRead:      {},
		PermExpenseRead:       {},
		PermExpenseSubmit:     {},
		PermExpenseApprove:    {},
		PermPerformanceRead:   {},
		PermPerformanceWrite:  {},
		PermRecruitmentRead:   {},
	},
	RoleEmployee: {
		PermOrgRead:          {},
		PermLeaveRead:        {},
		PermLeaveApply:       {},
		PermAttendanceRead:   {},
		PermAttendanceWrite:  {},
		PermDocumentRead:     {},
		PermDocumentWrite:    {},
		PermExpenseRead:      {},
		PermExpenseSubmit:    {},
		PermPerformanceRead:  {},
		PermPerformanceWrite: {},
		PermPayrollRead:      {},
	},
}

// IsValidRole reports whether r is a supported organization role.
func IsValidRole(r string) bool {
	_, ok := rolePermissions[Role(r)]
	return ok
}

// AuthPrincipal represents the authenticated user identity (before tenant resolution).
type AuthPrincipal struct {
	UserID             uuid.UUID
	IsPlatformOperator bool
}

// TenantContext represents an authenticated, active organization membership context.
type TenantContext struct {
	OrganizationID uuid.UUID
	MembershipID   uuid.UUID
	UserID         uuid.UUID
	Role           Role
}

// HasPermission checks whether the tenant context's role grants perm (deny by default).
func (tc TenantContext) HasPermission(perm Permission) bool {
	perms, ok := rolePermissions[tc.Role]
	if !ok {
		return false
	}
	_, allowed := perms[perm]
	return allowed
}

type ctxKey string

const (
	principalKey ctxKey = "auth_principal"
	tenantKey    ctxKey = "tenant_context"
)

func WithAuthPrincipal(ctx context.Context, p AuthPrincipal) context.Context {
	return context.WithValue(ctx, principalKey, p)
}

func AuthPrincipalFromContext(ctx context.Context) (AuthPrincipal, bool) {
	p, ok := ctx.Value(principalKey).(AuthPrincipal)
	return p, ok
}

func WithTenantContext(ctx context.Context, tc TenantContext) context.Context {
	return context.WithValue(ctx, tenantKey, tc)
}

func FromContext(ctx context.Context) (TenantContext, bool) {
	tc, ok := ctx.Value(tenantKey).(TenantContext)
	return tc, ok
}
