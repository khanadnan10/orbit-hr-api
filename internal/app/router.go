package app

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/khanadnan10/orbit-hr-api/internal/middleware"
	attendancehttp "github.com/khanadnan10/orbit-hr-api/internal/modules/attendance/transport/http"
	documenthttp "github.com/khanadnan10/orbit-hr-api/internal/modules/document/transport/http"
	employeehttp "github.com/khanadnan10/orbit-hr-api/internal/modules/employee/transport/http"
	expensehttp "github.com/khanadnan10/orbit-hr-api/internal/modules/expense/transport/http"
	identityhttp "github.com/khanadnan10/orbit-hr-api/internal/modules/identity/transport/http"
	leavehttp "github.com/khanadnan10/orbit-hr-api/internal/modules/leave/transport/http"
	notificationhttp "github.com/khanadnan10/orbit-hr-api/internal/modules/notification/transport/http"
	orghttp "github.com/khanadnan10/orbit-hr-api/internal/modules/organization/transport/http"
	payrollhttp "github.com/khanadnan10/orbit-hr-api/internal/modules/payroll/transport/http"
	performancehttp "github.com/khanadnan10/orbit-hr-api/internal/modules/performance/transport/http"
	platformhttp "github.com/khanadnan10/orbit-hr-api/internal/modules/platform/transport/http"
	recruitmenthttp "github.com/khanadnan10/orbit-hr-api/internal/modules/recruitment/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/config"
	httpx "github.com/khanadnan10/orbit-hr-api/internal/platform/http"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/metrics"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/security"
)

// ReadinessChecker checks whether a backing dependency (such as PostgreSQL) is reachable.
type ReadinessChecker interface {
	Ping(ctx context.Context) error
}

// Dependencies holds the runtime dependencies required by the HTTP router.
type Dependencies struct {
	Config         config.Config
	Logger         *slog.Logger
	DB             ReadinessChecker
	Metrics        *metrics.Collector
	JWT            *security.JWTManager
	TenantResolver middleware.TenantResolver
	Identity       *identityhttp.Handler
	Organization   *orghttp.Handler
	Employee       *employeehttp.Handler
	Leave          *leavehttp.Handler
	Attendance     *attendancehttp.Handler
	Document       *documenthttp.Handler
	Expense        *expensehttp.Handler
	Performance    *performancehttp.Handler
	Payroll        *payrollhttp.Handler
	Recruitment    *recruitmenthttp.Handler
	Notification   *notificationhttp.Handler
	Platform       *platformhttp.Handler
}

// NewRouter builds the root http.Handler with routes and baseline middleware.
func NewRouter(deps Dependencies) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", handleHealth)
	mux.HandleFunc("GET /ready", handleReady(deps.DB))
	if deps.Metrics != nil {
		mux.HandleFunc("GET /metrics", deps.Metrics.Handler)
	}

	if deps.Identity != nil && deps.JWT != nil && deps.TenantResolver != nil {
		auth := middleware.Authenticate(deps.JWT)
		tenant := middleware.RequireTenant(deps.TenantResolver)
		authLimiter := middleware.NewRateLimiter(30, 10)

		// Public auth & invitation acceptance (rate-limited)
		mux.Handle("POST /api/v1/auth/login", authLimiter.Limit(http.HandlerFunc(deps.Identity.Login)))
		mux.Handle("POST /api/v1/auth/refresh", authLimiter.Limit(http.HandlerFunc(deps.Identity.Refresh)))
		mux.HandleFunc("POST /api/v1/auth/logout", deps.Identity.Logout)
		mux.Handle("POST /api/v1/auth/password-reset/request", authLimiter.Limit(http.HandlerFunc(deps.Identity.RequestPasswordReset)))
		mux.Handle("POST /api/v1/auth/password-reset/confirm", authLimiter.Limit(http.HandlerFunc(deps.Identity.ConfirmPasswordReset)))
		mux.Handle("POST /api/v1/invitations/accept", authLimiter.Limit(http.HandlerFunc(deps.Identity.AcceptInvitation)))

		// Authenticated user self-service
		mux.Handle("GET /api/v1/me", auth(http.HandlerFunc(deps.Identity.Me)))

		// Platform operator endpoints
		mux.Handle("POST /api/v1/platform/organizations",
			middleware.Chain(http.HandlerFunc(deps.Identity.ProvisionOrganization), auth, middleware.RequirePlatformOperator))
		mux.Handle("PATCH /api/v1/platform/organizations/{organizationID}/status",
			middleware.Chain(http.HandlerFunc(deps.Identity.UpdateOrganizationStatus), auth, middleware.RequirePlatformOperator))

		// Tenant-scoped organization endpoints
		mux.Handle("GET /api/v1/organization",
			middleware.Chain(http.HandlerFunc(deps.Identity.GetOrganization), auth, tenant))
		mux.Handle("GET /api/v1/memberships",
			middleware.Chain(http.HandlerFunc(deps.Identity.ListMemberships), auth, tenant))
		mux.Handle("POST /api/v1/memberships/invite",
			middleware.Chain(http.HandlerFunc(deps.Identity.InviteMember), auth, tenant))
		mux.Handle("PATCH /api/v1/memberships/{membershipID}",
			middleware.Chain(http.HandlerFunc(deps.Identity.UpdateMembership), auth, tenant))
		mux.Handle("GET /api/v1/audit-logs",
			middleware.Chain(http.HandlerFunc(deps.Identity.ListAuditLogs), auth, tenant))

		if deps.Organization != nil {
			mux.Handle("GET /api/v1/departments",
				middleware.Chain(http.HandlerFunc(deps.Organization.ListDepartments), auth, tenant))
			mux.Handle("POST /api/v1/departments",
				middleware.Chain(http.HandlerFunc(deps.Organization.CreateDepartment), auth, tenant))
			mux.Handle("GET /api/v1/designations",
				middleware.Chain(http.HandlerFunc(deps.Organization.ListDesignations), auth, tenant))
			mux.Handle("POST /api/v1/designations",
				middleware.Chain(http.HandlerFunc(deps.Organization.CreateDesignation), auth, tenant))
			mux.Handle("GET /api/v1/locations",
				middleware.Chain(http.HandlerFunc(deps.Organization.ListLocations), auth, tenant))
			mux.Handle("POST /api/v1/locations",
				middleware.Chain(http.HandlerFunc(deps.Organization.CreateLocation), auth, tenant))
		}

		if deps.Employee != nil {
			mux.Handle("GET /api/v1/employees",
				middleware.Chain(http.HandlerFunc(deps.Employee.List), auth, tenant))
			mux.Handle("GET /api/v1/employees/export",
				middleware.Chain(http.HandlerFunc(deps.Employee.Export), auth, tenant))
			mux.Handle("GET /api/v1/employees/me",
				middleware.Chain(http.HandlerFunc(deps.Employee.Me), auth, tenant))
			mux.Handle("POST /api/v1/employees",
				middleware.Chain(http.HandlerFunc(deps.Employee.Create), auth, tenant))
			mux.Handle("GET /api/v1/employees/{employeeID}",
				middleware.Chain(http.HandlerFunc(deps.Employee.Get), auth, tenant))
			mux.Handle("PATCH /api/v1/employees/{employeeID}",
				middleware.Chain(http.HandlerFunc(deps.Employee.Update), auth, tenant))
			mux.Handle("POST /api/v1/employees/{employeeID}/deactivate",
				middleware.Chain(http.HandlerFunc(deps.Employee.Deactivate), auth, tenant))
			mux.Handle("GET /api/v1/employees/{employeeID}/history",
				middleware.Chain(http.HandlerFunc(deps.Employee.History), auth, tenant))
		}

		if deps.Leave != nil {
			mux.Handle("GET /api/v1/leave-types",
				middleware.Chain(http.HandlerFunc(deps.Leave.ListLeaveTypes), auth, tenant))
			mux.Handle("POST /api/v1/leave-types",
				middleware.Chain(http.HandlerFunc(deps.Leave.CreateLeaveType), auth, tenant))
			mux.Handle("GET /api/v1/holidays",
				middleware.Chain(http.HandlerFunc(deps.Leave.ListHolidays), auth, tenant))
			mux.Handle("POST /api/v1/holidays",
				middleware.Chain(http.HandlerFunc(deps.Leave.CreateHoliday), auth, tenant))
			mux.Handle("POST /api/v1/leave-balances/grant",
				middleware.Chain(http.HandlerFunc(deps.Leave.GrantBalance), auth, tenant))
			mux.Handle("GET /api/v1/employees/{employeeID}/leave-balances",
				middleware.Chain(http.HandlerFunc(deps.Leave.ListEmployeeBalances), auth, tenant))
			mux.Handle("GET /api/v1/leave-requests",
				middleware.Chain(http.HandlerFunc(deps.Leave.ListRequests), auth, tenant))
			mux.Handle("POST /api/v1/leave-requests",
				middleware.Chain(http.HandlerFunc(deps.Leave.SubmitRequest), auth, tenant))
			mux.Handle("POST /api/v1/leave-requests/{requestID}/approve",
				middleware.Chain(http.HandlerFunc(deps.Leave.ApproveRequest), auth, tenant))
			mux.Handle("POST /api/v1/leave-requests/{requestID}/reject",
				middleware.Chain(http.HandlerFunc(deps.Leave.RejectRequest), auth, tenant))
			mux.Handle("POST /api/v1/leave-requests/{requestID}/cancel",
				middleware.Chain(http.HandlerFunc(deps.Leave.CancelRequest), auth, tenant))
		}

		if deps.Attendance != nil {
			mux.Handle("POST /api/v1/attendance-events",
				middleware.Chain(http.HandlerFunc(deps.Attendance.RecordEvent), auth, tenant))
			mux.Handle("GET /api/v1/attendance-days",
				middleware.Chain(http.HandlerFunc(deps.Attendance.ListDays), auth, tenant))
			mux.Handle("GET /api/v1/attendance-corrections",
				middleware.Chain(http.HandlerFunc(deps.Attendance.ListCorrections), auth, tenant))
			mux.Handle("POST /api/v1/attendance-corrections",
				middleware.Chain(http.HandlerFunc(deps.Attendance.RequestCorrection), auth, tenant))
			mux.Handle("POST /api/v1/attendance-corrections/{correctionID}/approve",
				middleware.Chain(http.HandlerFunc(deps.Attendance.ApproveCorrection), auth, tenant))
			mux.Handle("POST /api/v1/attendance-corrections/{correctionID}/reject",
				middleware.Chain(http.HandlerFunc(deps.Attendance.RejectCorrection), auth, tenant))
		}

		if deps.Document != nil {
			mux.Handle("POST /api/v1/employees/{employeeID}/documents",
				middleware.Chain(http.HandlerFunc(deps.Document.Upload), auth, tenant))
			mux.Handle("GET /api/v1/employees/{employeeID}/documents",
				middleware.Chain(http.HandlerFunc(deps.Document.List), auth, tenant))
			mux.Handle("GET /api/v1/documents/{documentID}/download",
				middleware.Chain(http.HandlerFunc(deps.Document.Download), auth, tenant))
			mux.Handle("DELETE /api/v1/documents/{documentID}",
				middleware.Chain(http.HandlerFunc(deps.Document.Delete), auth, tenant))
		}

		if deps.Expense != nil {
			mux.Handle("GET /api/v1/expense-claims",
				middleware.Chain(http.HandlerFunc(deps.Expense.List), auth, tenant))
			mux.Handle("POST /api/v1/expense-claims",
				middleware.Chain(http.HandlerFunc(deps.Expense.Submit), auth, tenant))
			mux.Handle("POST /api/v1/expense-claims/{claimID}/approve",
				middleware.Chain(http.HandlerFunc(deps.Expense.Approve), auth, tenant))
			mux.Handle("POST /api/v1/expense-claims/{claimID}/reject",
				middleware.Chain(http.HandlerFunc(deps.Expense.Reject), auth, tenant))
			mux.Handle("POST /api/v1/expense-claims/{claimID}/reimburse",
				middleware.Chain(http.HandlerFunc(deps.Expense.Reimburse), auth, tenant))
		}

		if deps.Performance != nil {
			mux.Handle("GET /api/v1/review-cycles",
				middleware.Chain(http.HandlerFunc(deps.Performance.ListCycles), auth, tenant))
			mux.Handle("POST /api/v1/review-cycles",
				middleware.Chain(http.HandlerFunc(deps.Performance.CreateCycle), auth, tenant))
			mux.Handle("GET /api/v1/performance-goals",
				middleware.Chain(http.HandlerFunc(deps.Performance.ListGoals), auth, tenant))
			mux.Handle("POST /api/v1/performance-goals",
				middleware.Chain(http.HandlerFunc(deps.Performance.CreateGoal), auth, tenant))
			mux.Handle("PATCH /api/v1/performance-goals/{goalID}",
				middleware.Chain(http.HandlerFunc(deps.Performance.UpdateGoal), auth, tenant))
			mux.Handle("GET /api/v1/performance-reviews",
				middleware.Chain(http.HandlerFunc(deps.Performance.ListReviews), auth, tenant))
			mux.Handle("POST /api/v1/performance-reviews/self",
				middleware.Chain(http.HandlerFunc(deps.Performance.SubmitSelfReview), auth, tenant))
			mux.Handle("POST /api/v1/performance-reviews/manager",
				middleware.Chain(http.HandlerFunc(deps.Performance.SubmitManagerReview), auth, tenant))
		}

		if deps.Payroll != nil {
			mux.Handle("POST /api/v1/salary-structures",
				middleware.Chain(http.HandlerFunc(deps.Payroll.SetSalaryStructure), auth, tenant))
			mux.Handle("GET /api/v1/employees/{employeeID}/salary-structures",
				middleware.Chain(http.HandlerFunc(deps.Payroll.ListEmployeeSalaries), auth, tenant))
			mux.Handle("POST /api/v1/payroll-runs",
				middleware.Chain(http.HandlerFunc(deps.Payroll.CreatePayrollRun), auth, tenant))
			mux.Handle("POST /api/v1/payroll-runs/{runID}/finalize",
				middleware.Chain(http.HandlerFunc(deps.Payroll.FinalizePayrollRun), auth, tenant))
			mux.Handle("GET /api/v1/payslips",
				middleware.Chain(http.HandlerFunc(deps.Payroll.ListPayslips), auth, tenant))
		}

		if deps.Recruitment != nil {
			mux.Handle("GET /api/v1/job-postings",
				middleware.Chain(http.HandlerFunc(deps.Recruitment.ListJobs), auth, tenant))
			mux.Handle("POST /api/v1/job-postings",
				middleware.Chain(http.HandlerFunc(deps.Recruitment.CreateJob), auth, tenant))
			mux.Handle("GET /api/v1/candidates",
				middleware.Chain(http.HandlerFunc(deps.Recruitment.ListCandidates), auth, tenant))
			mux.Handle("POST /api/v1/candidates",
				middleware.Chain(http.HandlerFunc(deps.Recruitment.AddCandidate), auth, tenant))
			mux.Handle("PATCH /api/v1/candidates/{candidateID}/stage",
				middleware.Chain(http.HandlerFunc(deps.Recruitment.UpdateStage), auth, tenant))
			mux.Handle("POST /api/v1/candidates/{candidateID}/hire",
				middleware.Chain(http.HandlerFunc(deps.Recruitment.Hire), auth, tenant))
		}

		if deps.Notification != nil {
			mux.Handle("POST /api/v1/devices",
				middleware.Chain(http.HandlerFunc(deps.Notification.RegisterDevice), auth, tenant))
			mux.Handle("POST /api/v1/devices/unregister",
				middleware.Chain(http.HandlerFunc(deps.Notification.UnregisterDevice), auth, tenant))
		}

		if deps.Platform != nil {
			mux.Handle("GET /api/v1/platform/plans",
				middleware.Chain(http.HandlerFunc(deps.Platform.ListPlans), auth, middleware.RequirePlatformOperator))
			mux.Handle("POST /api/v1/platform/plans",
				middleware.Chain(http.HandlerFunc(deps.Platform.CreatePlan), auth, middleware.RequirePlatformOperator))
			mux.Handle("PUT /api/v1/platform/organizations/{organizationID}/subscription",
				middleware.Chain(http.HandlerFunc(deps.Platform.AssignSubscription), auth, middleware.RequirePlatformOperator))
			mux.Handle("POST /api/v1/platform/organizations/{organizationID}/support-access",
				middleware.Chain(http.HandlerFunc(deps.Platform.GrantSupportAccess), auth, middleware.RequirePlatformOperator))
			mux.Handle("POST /api/v1/platform/support-access/{grantID}/revoke",
				middleware.Chain(http.HandlerFunc(deps.Platform.RevokeSupportAccess), auth, middleware.RequirePlatformOperator))
			mux.Handle("GET /api/v1/subscription",
				middleware.Chain(http.HandlerFunc(deps.Platform.GetOrganizationSubscription), auth, tenant))
		}
	}

	mws := []func(http.Handler) http.Handler{
		middleware.RequestID,
		middleware.Recover(deps.Logger),
		middleware.AccessLog(deps.Logger),
		middleware.SecurityHeaders(deps.Config.MaxBodyBytes),
		middleware.CORS(deps.Config.CORSAllowedOrigins),
	}
	if deps.Metrics != nil {
		mws = append(mws, deps.Metrics.Middleware)
	}
	return middleware.Chain(mux, mws...)
}

func handleHealth(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func handleReady(db ReadinessChecker) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if db == nil {
			httpx.WriteError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "Database is not configured.")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		if err := db.Ping(ctx); err != nil {
			httpx.WriteError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "Database is not ready.")
			return
		}

		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	}
}
