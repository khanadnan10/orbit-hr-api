package expense_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/khanadnan10/orbit-hr-api/generated/db"
	"github.com/khanadnan10/orbit-hr-api/internal/app"
	"github.com/khanadnan10/orbit-hr-api/internal/middleware"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/audit"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/employee"
	employeehttp "github.com/khanadnan10/orbit-hr-api/internal/modules/employee/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/expense"
	expensehttp "github.com/khanadnan10/orbit-hr-api/internal/modules/expense/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/identity"
	identityhttp "github.com/khanadnan10/orbit-hr-api/internal/modules/identity/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/notification"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/config"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/logger"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/security"
)

func setupExpenseEnv(t *testing.T) (*pgxpool.Pool, http.Handler) {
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

	_, err = pool.Exec(ctx, "TRUNCATE TABLE expense_claims, employee_documents, employees, outbox_events, audit_logs, invitations, refresh_tokens, memberships, organizations, user_credentials, users RESTART IDENTITY CASCADE")
	if err != nil {
		t.Fatalf("truncate tables: %v", err)
	}

	log := logger.NewWithWriter(io.Discard, "orbit-hr-api", "test", slog.LevelInfo)
	jwtMgr, _ := security.NewJWTManager([]byte("test-signing-key-at-least-32-bytes-long"), "orbit-hr-api", "orbit-hr-clients", 15*time.Minute)
	auditRec := audit.NewRecorder()
	outboxRec := notification.NewOutboxRecorder()
	idSvc := identity.NewService(pool, jwtMgr, auditRec, []byte("test-refresh-pepper-at-least-32-bytes"), 24*time.Hour)
	empSvc := employee.NewService(pool, auditRec)
	expSvc := expense.NewService(pool, auditRec, outboxRec)

	router := app.NewRouter(app.Dependencies{
		Config:         config.Config{AppEnv: "test", MaxBodyBytes: 1 << 20},
		Logger:         log,
		DB:             pool,
		JWT:            jwtMgr,
		TenantResolver: idSvc,
		Identity:       identityhttp.NewHandler(idSvc, auditRec, pool),
		Employee:       employeehttp.NewHandler(empSvc),
		Expense:        expensehttp.NewHandler(expSvc),
	})
	return pool, router
}

func doExpReq(t *testing.T, h http.Handler, method, path, token, orgID, idemKey string, body any) *httptest.ResponseRecorder {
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

func TestExpenseLifecycleIdempotencyAndIsolation(t *testing.T) {
	pool, router := setupExpenseEnv(t)

	ctx := context.Background()
	q := db.New(pool)
	ops, _ := q.CreateUser(ctx, db.CreateUserParams{
		Email: "ops@orbit.test", FullName: "Ops", Status: "active", IsPlatformOperator: true,
		EmailVerifiedAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	})
	hash, _ := security.HashPassword("OpsPass!123")
	_ = q.UpsertUserCredential(ctx, db.UpsertUserCredentialParams{UserID: ops.ID, PasswordHash: hash})

	opsLogin := doExpReq(t, router, http.MethodPost, "/api/v1/auth/login", "", "", "", map[string]string{
		"email": "ops@orbit.test", "password": "OpsPass!123",
	})
	var ol struct {
		Tokens identity.TokenPair `json:"tokens"`
	}
	_ = json.NewDecoder(opsLogin.Body).Decode(&ol)
	opsToken := ol.Tokens.AccessToken

	provAndLogin := func(name, slug, email string) (string, string) {
		r := doExpReq(t, router, http.MethodPost, "/api/v1/platform/organizations", opsToken, "", "", map[string]string{
			"name": name, "slug": slug, "owner_email": email, "owner_full_name": name, "owner_password": "Password!123",
		})
		var p identity.ProvisionOrganizationResult
		_ = json.NewDecoder(r.Body).Decode(&p)
		l := doExpReq(t, router, http.MethodPost, "/api/v1/auth/login", "", "", "", map[string]string{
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

	empRes := doExpReq(t, router, http.MethodPost, "/api/v1/employees", tokenA, orgA, "", map[string]any{
		"employee_number": "EMP-1", "full_name": "Dev One", "work_email": "dev@alpha.test", "joining_date": "2026-01-01",
	})
	var empBody struct {
		Employee employee.EmployeeDTO `json:"employee"`
	}
	_ = json.NewDecoder(empRes.Body).Decode(&empBody)
	empA := empBody.Employee.ID

	// 1. Idempotent expense claim submission
	var claimID string
	for i := 0; i < 2; i++ {
		r := doExpReq(t, router, http.MethodPost, "/api/v1/expense-claims", tokenA, orgA, "exp-idem-1", map[string]any{
			"employee_id":  empA,
			"category":     "travel",
			"amount":       "1250.50",
			"currency":     "INR",
			"expense_date": "2026-03-02",
			"description":  "Client visit cab",
		})
		if r.Code != http.StatusCreated {
			t.Fatalf("submit %d failed: %d %s", i, r.Code, r.Body.String())
		}
		var cb struct {
			Claim expense.ClaimDTO `json:"expense_claim"`
		}
		_ = json.NewDecoder(r.Body).Decode(&cb)
		if cb.Claim.Amount != "1250.50" {
			t.Fatalf("expected 1250.50, got %s", cb.Claim.Amount)
		}
		if i == 0 {
			claimID = cb.Claim.ID.String()
		} else if cb.Claim.ID.String() != claimID {
			t.Fatalf("expected idempotent claim ID %s, got %s", claimID, cb.Claim.ID.String())
		}
	}

	// 2. Non-existent / cross-tenant receipt_document_id rejected with 400
	badReceipt := doExpReq(t, router, http.MethodPost, "/api/v1/expense-claims", tokenA, orgA, "", map[string]any{
		"employee_id":         empA,
		"category":            "meals",
		"amount":              "500.00",
		"expense_date":        "2026-03-03",
		"description":         "Team lunch",
		"receipt_document_id": uuid.New(),
	})
	if badReceipt.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid receipt_document_id, got %d", badReceipt.Code)
	}

	// 3. Cross-tenant approval rejected with 404
	if r := doExpReq(t, router, http.MethodPost, "/api/v1/expense-claims/"+claimID+"/approve", tokenB, orgB, "", nil); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for cross-tenant expense approve, got %d", r.Code)
	}

	// 4. Lifecycle: pending -> approved -> reimbursed, then reject -> 409
	if r := doExpReq(t, router, http.MethodPost, "/api/v1/expense-claims/"+claimID+"/approve", tokenA, orgA, "", nil); r.Code != http.StatusOK {
		t.Fatalf("approve failed: %d %s", r.Code, r.Body.String())
	}
	if r := doExpReq(t, router, http.MethodPost, "/api/v1/expense-claims/"+claimID+"/reimburse", tokenA, orgA, "", nil); r.Code != http.StatusOK {
		t.Fatalf("reimburse failed: %d %s", r.Code, r.Body.String())
	}
	if r := doExpReq(t, router, http.MethodPost, "/api/v1/expense-claims/"+claimID+"/reject", tokenA, orgA, "", nil); r.Code != http.StatusConflict {
		t.Fatalf("expected 409 rejecting reimbursed claim, got %d", r.Code)
	}
}
