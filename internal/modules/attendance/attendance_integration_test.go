package attendance_test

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
	"github.com/khanadnan10/orbit-hr-api/internal/modules/attendance"
	attendancehttp "github.com/khanadnan10/orbit-hr-api/internal/modules/attendance/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/audit"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/employee"
	employeehttp "github.com/khanadnan10/orbit-hr-api/internal/modules/employee/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/identity"
	identityhttp "github.com/khanadnan10/orbit-hr-api/internal/modules/identity/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/notification"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/config"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/logger"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/security"
)

func setupAttendanceEnv(t *testing.T) (*pgxpool.Pool, http.Handler) {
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

	_, err = pool.Exec(ctx, "TRUNCATE TABLE attendance_corrections, attendance_days, attendance_events, outbox_events, leave_requests, leave_balance_ledger, leave_balances, holidays, leave_types, employee_change_history, employees, locations, designations, departments, audit_logs, invitations, refresh_tokens, memberships, organizations, user_credentials, users RESTART IDENTITY CASCADE")
	if err != nil {
		t.Fatalf("truncate tables: %v", err)
	}

	log := logger.NewWithWriter(io.Discard, "orbit-hr-api", "test", slog.LevelInfo)
	jwtMgr, _ := security.NewJWTManager([]byte("test-signing-key-at-least-32-bytes-long"), "orbit-hr-api", "orbit-hr-clients", 15*time.Minute)
	auditRec := audit.NewRecorder()
	outboxRec := notification.NewOutboxRecorder()
	idSvc := identity.NewService(pool, jwtMgr, auditRec, []byte("test-refresh-pepper-at-least-32-bytes"), 24*time.Hour)
	empSvc := employee.NewService(pool, auditRec)
	attSvc := attendance.NewService(pool, auditRec, outboxRec)

	router := app.NewRouter(app.Dependencies{
		Config:         config.Config{AppEnv: "test", MaxBodyBytes: 1 << 20},
		Logger:         log,
		DB:             pool,
		JWT:            jwtMgr,
		TenantResolver: idSvc,
		Identity:       identityhttp.NewHandler(idSvc, auditRec, pool),
		Employee:       employeehttp.NewHandler(empSvc),
		Attendance:     attendancehttp.NewHandler(attSvc),
	})
	return pool, router
}

func doAttReq(t *testing.T, h http.Handler, method, path, token, orgID, idemKey string, body any) *httptest.ResponseRecorder {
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

func TestAttendanceIdempotencyConcurrencyAndIsolation(t *testing.T) {
	pool, router := setupAttendanceEnv(t)

	ctx := context.Background()
	q := db.New(pool)
	ops, _ := q.CreateUser(ctx, db.CreateUserParams{
		Email: "ops@orbit.test", FullName: "Ops", Status: "active", IsPlatformOperator: true,
		EmailVerifiedAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	})
	hash, _ := security.HashPassword("OpsPass!123")
	_ = q.UpsertUserCredential(ctx, db.UpsertUserCredentialParams{UserID: ops.ID, PasswordHash: hash})

	opsLogin := doAttReq(t, router, http.MethodPost, "/api/v1/auth/login", "", "", "", map[string]string{
		"email": "ops@orbit.test", "password": "OpsPass!123",
	})
	var ol struct {
		Tokens identity.TokenPair `json:"tokens"`
	}
	_ = json.NewDecoder(opsLogin.Body).Decode(&ol)
	opsToken := ol.Tokens.AccessToken

	provAndLogin := func(name, slug, email string) (string, string) {
		r := doAttReq(t, router, http.MethodPost, "/api/v1/platform/organizations", opsToken, "", "", map[string]string{
			"name": name, "slug": slug, "timezone": "Asia/Kolkata", "owner_email": email, "owner_full_name": name, "owner_password": "Password!123",
		})
		var p identity.ProvisionOrganizationResult
		_ = json.NewDecoder(r.Body).Decode(&p)
		l := doAttReq(t, router, http.MethodPost, "/api/v1/auth/login", "", "", "", map[string]string{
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

	empRes := doAttReq(t, router, http.MethodPost, "/api/v1/employees", tokenA, orgA, "", map[string]any{
		"employee_number": "EMP-1", "full_name": "Dev One", "work_email": "dev@alpha.test", "joining_date": "2026-01-01",
	})
	var empBody struct {
		Employee employee.EmployeeDTO `json:"employee"`
	}
	_ = json.NewDecoder(empRes.Body).Decode(&empBody)
	empA := empBody.Employee.ID

	// 1. Idempotent check-in at 2026-03-01T19:00:00Z (2026-03-02 00:30 IST)
	checkInTime := time.Date(2026, 3, 1, 19, 0, 0, 0, time.UTC)
	var firstID string
	for i := 0; i < 2; i++ {
		r := doAttReq(t, router, http.MethodPost, "/api/v1/attendance-events", tokenA, orgA, "att-idem-1", map[string]any{
			"employee_id": empA, "event_type": "check_in", "occurred_at": checkInTime, "source": "mobile",
		})
		if r.Code != http.StatusCreated {
			t.Fatalf("check-in %d failed: %d %s", i, r.Code, r.Body.String())
		}
		var ev struct {
			Event attendance.EventDTO `json:"attendance_event"`
		}
		_ = json.NewDecoder(r.Body).Decode(&ev)
		if ev.Event.AttendanceDate != "2026-03-02" {
			t.Fatalf("expected IST date 2026-03-02, got %s", ev.Event.AttendanceDate)
		}
		if i == 0 {
			firstID = ev.Event.ID.String()
		} else if ev.Event.ID.String() != firstID {
			t.Fatalf("expected idempotent event ID %s, got %s", firstID, ev.Event.ID.String())
		}
	}

	// 2. Concurrent check-out and second check-in on same day
	checkOutTime := checkInTime.Add(8 * time.Hour)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		doAttReq(t, router, http.MethodPost, "/api/v1/attendance-events", tokenA, orgA, "", map[string]any{
			"employee_id": empA, "event_type": "check_out", "occurred_at": checkOutTime,
		})
	}()
	go func() {
		defer wg.Done()
		doAttReq(t, router, http.MethodPost, "/api/v1/attendance-events", tokenA, orgA, "", map[string]any{
			"employee_id": empA, "event_type": "check_in", "occurred_at": checkInTime.Add(15 * time.Minute),
		})
	}()
	wg.Wait()

	daysRes := doAttReq(t, router, http.MethodGet, "/api/v1/attendance-days?from=2026-03-01&to=2026-03-05", tokenA, orgA, "", nil)
	if daysRes.Code != http.StatusOK {
		t.Fatalf("list days: %d", daysRes.Code)
	}
	var daysBody struct {
		Days []attendance.DayDTO `json:"attendance_days"`
	}
	_ = json.NewDecoder(daysRes.Body).Decode(&daysBody)
	if len(daysBody.Days) != 1 || daysBody.Days[0].WorkedMinutes != 480 || daysBody.Days[0].Status != "present" {
		t.Fatalf("expected 1 present day with 480 worked_minutes, got %+v", daysBody.Days)
	}

	// Tenant B cannot see Tenant A's attendance days
	daysB := doAttReq(t, router, http.MethodGet, "/api/v1/attendance-days?from=2026-03-01&to=2026-03-05", tokenB, orgB, "", nil)
	var daysBBody struct {
		Days []attendance.DayDTO `json:"attendance_days"`
	}
	_ = json.NewDecoder(daysB.Body).Decode(&daysBBody)
	if len(daysBBody.Days) != 0 {
		t.Fatalf("expected 0 attendance days in Tenant B, got %d", len(daysBBody.Days))
	}

	// 3. Regularization request & approval
	corrRes := doAttReq(t, router, http.MethodPost, "/api/v1/attendance-corrections", tokenA, orgA, "", map[string]any{
		"employee_id":            empA,
		"attendance_date":        "2026-03-02",
		"requested_check_out_at": checkInTime.Add(9 * time.Hour),
		"reason":                 "Forgot to punch out on time",
	})
	if corrRes.Code != http.StatusCreated {
		t.Fatalf("request correction: %d %s", corrRes.Code, corrRes.Body.String())
	}
	var corrBody struct {
		Correction attendance.CorrectionDTO `json:"attendance_correction"`
	}
	_ = json.NewDecoder(corrRes.Body).Decode(&corrBody)
	corrID := corrBody.Correction.ID.String()

	// Cross-tenant approval must fail with 404
	if r := doAttReq(t, router, http.MethodPost, "/api/v1/attendance-corrections/"+corrID+"/approve", tokenB, orgB, "", nil); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for cross-tenant correction approve, got %d", r.Code)
	}

	// Approve in Tenant A
	if r := doAttReq(t, router, http.MethodPost, "/api/v1/attendance-corrections/"+corrID+"/approve", tokenA, orgA, "", nil); r.Code != http.StatusOK {
		t.Fatalf("approve correction: %d %s", r.Code, r.Body.String())
	}

	// Verify attendance day is now regularized with 540 worked_minutes
	daysAfter := doAttReq(t, router, http.MethodGet, "/api/v1/attendance-days?from=2026-03-01&to=2026-03-05", tokenA, orgA, "", nil)
	var daysAfterBody struct {
		Days []attendance.DayDTO `json:"attendance_days"`
	}
	_ = json.NewDecoder(daysAfter.Body).Decode(&daysAfterBody)
	if len(daysAfterBody.Days) != 1 || daysAfterBody.Days[0].Status != "regularized" || daysAfterBody.Days[0].WorkedMinutes != 540 {
		t.Fatalf("expected regularized day with 540 mins, got %+v", daysAfterBody.Days)
	}
}
