package leave_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/khanadnan10/orbit-hr-api/generated/db"
	"github.com/khanadnan10/orbit-hr-api/internal/app"
	"github.com/khanadnan10/orbit-hr-api/internal/middleware"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/audit"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/employee"
	employeehttp "github.com/khanadnan10/orbit-hr-api/internal/modules/employee/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/identity"
	identityhttp "github.com/khanadnan10/orbit-hr-api/internal/modules/identity/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/leave"
	leavehttp "github.com/khanadnan10/orbit-hr-api/internal/modules/leave/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/notification"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/config"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/logger"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/security"
)

func setupLeaveEnv(t *testing.T) (*pgxpool.Pool, http.Handler, *notification.Worker) {
	t.Helper()
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		t.Skip("DATABASE_URL not set; skipping PostgreSQL integration test")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatalf("connect db: %v", err)
	}
	t.Cleanup(pool.Close)

	_, err = pool.Exec(ctx, "TRUNCATE TABLE outbox_events, leave_requests, leave_balance_ledger, leave_balances, holidays, leave_types, employee_change_history, employees, locations, designations, departments, audit_logs, invitations, refresh_tokens, memberships, organizations, user_credentials, users RESTART IDENTITY CASCADE")
	if err != nil {
		t.Fatalf("truncate tables: %v", err)
	}

	log := logger.NewWithWriter(io.Discard, "orbit-hr-api", "test", slog.LevelInfo)
	jwtMgr, _ := security.NewJWTManager([]byte("test-signing-key-at-least-32-bytes-long"), "orbit-hr-api", "orbit-hr-clients", 15*time.Minute)
	auditRec := audit.NewRecorder()
	outboxRec := notification.NewOutboxRecorder()
	idSvc := identity.NewService(pool, jwtMgr, auditRec, []byte("test-refresh-pepper-at-least-32-bytes"), 24*time.Hour)
	empSvc := employee.NewService(pool, auditRec)
	leaveSvc := leave.NewService(pool, auditRec, outboxRec)

	router := app.NewRouter(app.Dependencies{
		Config:         config.Config{AppEnv: "test", MaxBodyBytes: 1 << 20},
		Logger:         log,
		DB:             pool,
		JWT:            jwtMgr,
		TenantResolver: idSvc,
		Identity:       identityhttp.NewHandler(idSvc, auditRec, pool),
		Employee:       employeehttp.NewHandler(empSvc),
		Leave:          leavehttp.NewHandler(leaveSvc),
	})

	worker := notification.NewWorker(pool, notification.NewLogEventHandler(log), log)
	return pool, router, worker
}

func doReq(t *testing.T, h http.Handler, method, path, token, orgID, idemKey string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if orgID != "" {
		req.Header.Set(middleware.OrganizationIDHeader, orgID)
	}
	if idemKey != "" {
		req.Header.Set("Idempotency-Key", idemKey)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestLeaveConcurrencyIdempotencyAndIsolation(t *testing.T) {
	pool, router, worker := setupLeaveEnv(t)

	// Seed platform operator and provision Tenant A & Tenant B
	ctx := context.Background()
	q := db.New(pool)
	ops, _ := q.CreateUser(ctx, db.CreateUserParams{
		Email: "ops@orbit.test", FullName: "Ops", Status: "active", IsPlatformOperator: true,
		EmailVerifiedAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	})
	hash, _ := security.HashPassword("OpsPass!123")
	_ = q.UpsertUserCredential(ctx, db.UpsertUserCredentialParams{UserID: ops.ID, PasswordHash: hash})

	opsLogin := doReq(t, router, http.MethodPost, "/api/v1/auth/login", "", "", "", map[string]string{
		"email": "ops@orbit.test", "password": "OpsPass!123",
	})
	var ol struct {
		Tokens identity.TokenPair `json:"tokens"`
	}
	_ = json.NewDecoder(opsLogin.Body).Decode(&ol)
	opsToken := ol.Tokens.AccessToken

	provAndLogin := func(name, slug, email string) (string, string) {
		r := doReq(t, router, http.MethodPost, "/api/v1/platform/organizations", opsToken, "", "", map[string]string{
			"name": name, "slug": slug, "owner_email": email, "owner_full_name": name, "owner_password": "Password!123",
		})
		var p identity.ProvisionOrganizationResult
		_ = json.NewDecoder(r.Body).Decode(&p)
		l := doReq(t, router, http.MethodPost, "/api/v1/auth/login", "", "", "", map[string]string{
			"email": email, "password": "Password!123",
		})
		var lb struct {
			Tokens identity.TokenPair `json:"tokens"`
		}
		_ = json.NewDecoder(l.Body).Decode(&lb)
		return p.Organization.ID.String(), lb.Tokens.AccessToken
	}

	orgA, tokenA := provAndLogin("Alpha", "alpha", "a@alpha.test")
	orgB, tokenB := provAndLogin("Beta", "beta", "b@beta.test")

	// Create employee in Tenant A
	empRes := doReq(t, router, http.MethodPost, "/api/v1/employees", tokenA, orgA, "", map[string]any{
		"employee_number": "EMP-1", "full_name": "Dev One", "work_email": "dev@alpha.test", "joining_date": "2026-01-01",
	})
	var empBody struct {
		Employee employee.EmployeeDTO `json:"employee"`
	}
	_ = json.NewDecoder(empRes.Body).Decode(&empBody)
	empA := empBody.Employee.ID

	// Create leave type in Tenant A (exclude weekends & holidays)
	ltRes := doReq(t, router, http.MethodPost, "/api/v1/leave-types", tokenA, orgA, "", map[string]any{
		"code": "AL", "name": "Annual Leave", "is_paid": true, "allow_half_day": true,
		"allow_negative_balance": false, "max_days_per_year": "12", "exclude_weekends": true, "exclude_holidays": true,
	})
	if ltRes.Code != http.StatusCreated {
		t.Fatalf("create leave type: %d %s", ltRes.Code, ltRes.Body.String())
	}
	var ltBody struct {
		LeaveType leave.LeaveTypeDTO `json:"leave_type"`
	}
	_ = json.NewDecoder(ltRes.Body).Decode(&ltBody)

	// Grant 2.00 days for 2026
	grantRes := doReq(t, router, http.MethodPost, "/api/v1/leave-balances/grant", tokenA, orgA, "", map[string]any{
		"employee_id": empA, "leave_type_id": ltBody.LeaveType.ID, "year": 2026, "days": "2", "reason": "Annual grant",
	})
	if grantRes.Code != http.StatusOK {
		t.Fatalf("grant balance: %d %s", grantRes.Code, grantRes.Body.String())
	}

	// 1. Idempotency: submitting twice with same Idempotency-Key creates only 1 request & deducts once
	for i := 0; i < 2; i++ {
		r := doReq(t, router, http.MethodPost, "/api/v1/leave-requests", tokenA, orgA, "idem-key-1", map[string]any{
			"employee_id": empA, "leave_type_id": ltBody.LeaveType.ID, "start_date": "2026-03-02", "end_date": "2026-03-02", "reason": "Personal",
		})
		if r.Code != http.StatusCreated {
			t.Fatalf("submit %d failed: %d %s", i, r.Code, r.Body.String())
		}
	}

	balRes := doReq(t, router, http.MethodGet, "/api/v1/employees/"+empA.String()+"/leave-balances?year=2026", tokenA, orgA, "", nil)
	var balBody struct {
		Balances []leave.LeaveBalanceDTO `json:"balances"`
	}
	_ = json.NewDecoder(balRes.Body).Decode(&balBody)
	if len(balBody.Balances) != 1 || balBody.Balances[0].AvailableDays != "1.00" || balBody.Balances[0].PendingDays != "1.00" {
		t.Fatalf("expected available=1.00 pending=1.00 after idempotent submit, got %+v", balBody.Balances)
	}

	// 2. Concurrency: two goroutines simultaneously request 1.00 day each (different dates) when only 1.00 day remains.
	// Exactly one must succeed (201) and one must fail with 422 INSUFFICIENT_LEAVE_BALANCE.
	var wg sync.WaitGroup
	codes := make([]int, 2)
	dates := []string{"2026-03-09", "2026-03-16"}
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			r := doReq(t, router, http.MethodPost, "/api/v1/leave-requests", tokenA, orgA, "", map[string]any{
				"employee_id": empA, "leave_type_id": ltBody.LeaveType.ID, "start_date": dates[idx], "end_date": dates[idx],
			})
			codes[idx] = r.Code
		}(i)
	}
	wg.Wait()

	createdCount, insufficientCount := 0, 0
	for _, c := range codes {
		if c == http.StatusCreated {
			createdCount++
		} else if c == http.StatusUnprocessableEntity {
			insufficientCount++
		}
	}
	if createdCount != 1 || insufficientCount != 1 {
		t.Fatalf("expected 1 created and 1 insufficient balance under concurrency, got codes=%v", codes)
	}

	// 3. List requests & test cross-tenant isolation on approval
	listRes := doReq(t, router, http.MethodGet, "/api/v1/leave-requests", tokenA, orgA, "", nil)
	var listBody struct {
		LeaveRequests []leave.LeaveRequestDTO `json:"leave_requests"`
	}
	_ = json.NewDecoder(listRes.Body).Decode(&listBody)
	if len(listBody.LeaveRequests) != 2 {
		t.Fatalf("expected 2 leave requests, got %d", len(listBody.LeaveRequests))
	}
	reqID := listBody.LeaveRequests[0].ID.String()

	// Tenant B cannot approve Tenant A's leave request -> 404
	if r := doReq(t, router, http.MethodPost, "/api/v1/leave-requests/"+reqID+"/approve", tokenB, orgB, "", nil); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for cross-tenant leave approval, got %d", r.Code)
	}

	// Approve in Tenant A, then repeat approve idempotently, then try reject -> 409 conflict
	if r := doReq(t, router, http.MethodPost, "/api/v1/leave-requests/"+reqID+"/approve", tokenA, orgA, "", nil); r.Code != http.StatusOK {
		t.Fatalf("approve failed: %d %s", r.Code, r.Body.String())
	}
	if r := doReq(t, router, http.MethodPost, "/api/v1/leave-requests/"+reqID+"/approve", tokenA, orgA, "", nil); r.Code != http.StatusOK {
		t.Fatalf("idempotent repeat approve failed: %d", r.Code)
	}
	if r := doReq(t, router, http.MethodPost, "/api/v1/leave-requests/"+reqID+"/reject", tokenA, orgA, "", nil); r.Code != http.StatusConflict {
		t.Fatalf("expected 409 rejecting already approved request, got %d", r.Code)
	}

	// 4. Outbox worker processes queued events cleanly
	processed, err := worker.ProcessBatch(ctx, 10)
	if err != nil || processed == 0 {
		t.Fatalf("expected worker to process outbox events, processed=%d err=%v", processed, err)
	}

	// 5. Intra-tenant IDOR check: an employee-role user cannot submit leave or read balance for another employee
	invRes := doReq(t, router, http.MethodPost, "/api/v1/memberships/invite", tokenA, orgA, "", map[string]string{
		"email": "emp2@alpha.test", "full_name": "Emp Two", "role": "employee",
	})
	var invBody identity.InviteMemberResult
	_ = json.NewDecoder(invRes.Body).Decode(&invBody)
	_ = doReq(t, router, http.MethodPost, "/api/v1/invitations/accept", "", "", "", map[string]string{
		"token": invBody.InvitationToken, "password": "Emp2Pass!123",
	})
	emp2Login := doReq(t, router, http.MethodPost, "/api/v1/auth/login", "", "", "", map[string]string{
		"email": "emp2@alpha.test", "password": "Emp2Pass!123",
	})
	var e2l struct {
		Tokens identity.TokenPair `json:"tokens"`
	}
	_ = json.NewDecoder(emp2Login.Body).Decode(&e2l)
	emp2Token := e2l.Tokens.AccessToken

	if r := doReq(t, router, http.MethodGet, "/api/v1/employees/"+empA.String()+"/leave-balances?year=2026", emp2Token, orgA, "", nil); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for employee reading another employee's balance, got %d", r.Code)
	}
	if r := doReq(t, router, http.MethodPost, "/api/v1/leave-requests", emp2Token, orgA, "", map[string]any{
		"employee_id": empA, "leave_type_id": ltBody.LeaveType.ID, "start_date": "2026-04-01", "end_date": "2026-04-01",
	}); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for employee submitting leave for another employee, got %d", r.Code)
	}

	// 6. Cancel approved leave request restores balance and is idempotent
	if r := doReq(t, router, http.MethodPost, "/api/v1/leave-requests/"+reqID+"/cancel", emp2Token, orgA, "", nil); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when emp2 cancels empA leave, got %d", r.Code)
	}
	if r := doReq(t, router, http.MethodPost, "/api/v1/leave-requests/"+reqID+"/cancel", tokenA, orgA, "", map[string]string{"reason": "Plans changed"}); r.Code != http.StatusOK {
		t.Fatalf("cancel approved leave failed: %d %s", r.Code, r.Body.String())
	}
	if r := doReq(t, router, http.MethodPost, "/api/v1/leave-requests/"+reqID+"/cancel", tokenA, orgA, "", nil); r.Code != http.StatusOK {
		t.Fatalf("idempotent repeat cancel failed: %d", r.Code)
	}
	balAfterCancel := doReq(t, router, http.MethodGet, "/api/v1/employees/"+empA.String()+"/leave-balances?year=2026", tokenA, orgA, "", nil)
	var balAfterBody struct {
		Balances []leave.LeaveBalanceDTO `json:"balances"`
	}
	_ = json.NewDecoder(balAfterCancel.Body).Decode(&balAfterBody)
	if len(balAfterBody.Balances) != 1 || balAfterBody.Balances[0].AvailableDays != "1.00" || balAfterBody.Balances[0].UsedDays != "0.00" {
		t.Fatalf("expected available=1.00 used=0.00 after cancel, got %+v", balAfterBody.Balances)
	}

	// 7. DB hardening checks: append-only triggers & non-negative balance constraint
	if _, err := pool.Exec(ctx, "DELETE FROM audit_logs"); err == nil {
		t.Fatalf("expected DELETE on audit_logs to be rejected by trigger")
	}
	if _, err := pool.Exec(ctx, "UPDATE leave_balance_ledger SET delta_days = 0"); err == nil {
		t.Fatalf("expected UPDATE on leave_balance_ledger to be rejected by trigger")
	}
	if _, err := pool.Exec(ctx, "UPDATE leave_balances SET pending_days = -1"); err == nil {
		t.Fatalf("expected negative pending_days to be rejected by CHECK constraint")
	}
}
