package document_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/khanadnan10/orbit-hr-api/generated/db"
	"github.com/khanadnan10/orbit-hr-api/internal/app"
	"github.com/khanadnan10/orbit-hr-api/internal/middleware"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/audit"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/document"
	documenthttp "github.com/khanadnan10/orbit-hr-api/internal/modules/document/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/employee"
	employeehttp "github.com/khanadnan10/orbit-hr-api/internal/modules/employee/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/identity"
	identityhttp "github.com/khanadnan10/orbit-hr-api/internal/modules/identity/transport/http"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/config"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/logger"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/security"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/storage"
)

func setupDocEnv(t *testing.T) (*pgxpool.Pool, http.Handler) {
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

	_, err = pool.Exec(ctx, "TRUNCATE TABLE employee_documents, employees, audit_logs, invitations, refresh_tokens, memberships, organizations, user_credentials, users RESTART IDENTITY CASCADE")
	if err != nil {
		t.Fatalf("truncate tables: %v", err)
	}

	store, err := storage.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatalf("local store: %v", err)
	}

	log := logger.NewWithWriter(io.Discard, "orbit-hr-api", "test", slog.LevelInfo)
	jwtMgr, _ := security.NewJWTManager([]byte("test-signing-key-at-least-32-bytes-long"), "orbit-hr-api", "orbit-hr-clients", 15*time.Minute)
	auditRec := audit.NewRecorder()
	idSvc := identity.NewService(pool, jwtMgr, auditRec, []byte("test-refresh-pepper-at-least-32-bytes"), 24*time.Hour)
	empSvc := employee.NewService(pool, auditRec)
	docSvc := document.NewService(pool, store, auditRec)

	router := app.NewRouter(app.Dependencies{
		Config:         config.Config{AppEnv: "test", MaxBodyBytes: 6 << 20},
		Logger:         log,
		DB:             pool,
		JWT:            jwtMgr,
		TenantResolver: idSvc,
		Identity:       identityhttp.NewHandler(idSvc, auditRec, pool),
		Employee:       employeehttp.NewHandler(empSvc),
		Document:       documenthttp.NewHandler(docSvc),
	})
	return pool, router
}

func doDocJSON(t *testing.T, h http.Handler, method, path, token, orgID string, body any) *httptest.ResponseRecorder {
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
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func doMultipartUpload(t *testing.T, h http.Handler, path, token, orgID, docType, filename string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("document_type", docType)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	_, _ = fw.Write(content)
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set(middleware.OrganizationIDHeader, orgID)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestDocumentUploadValidationAndIsolation(t *testing.T) {
	pool, router := setupDocEnv(t)

	ctx := context.Background()
	q := db.New(pool)
	ops, _ := q.CreateUser(ctx, db.CreateUserParams{
		Email: "ops@orbit.test", FullName: "Ops", Status: "active", IsPlatformOperator: true,
		EmailVerifiedAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	})
	hash, _ := security.HashPassword("OpsPass!123")
	_ = q.UpsertUserCredential(ctx, db.UpsertUserCredentialParams{UserID: ops.ID, PasswordHash: hash})

	opsLogin := doDocJSON(t, router, http.MethodPost, "/api/v1/auth/login", "", "", map[string]string{
		"email": "ops@orbit.test", "password": "OpsPass!123",
	})
	var ol struct {
		Tokens identity.TokenPair `json:"tokens"`
	}
	_ = json.NewDecoder(opsLogin.Body).Decode(&ol)
	opsToken := ol.Tokens.AccessToken

	provAndLogin := func(name, slug, email string) (string, string) {
		r := doDocJSON(t, router, http.MethodPost, "/api/v1/platform/organizations", opsToken, "", map[string]string{
			"name": name, "slug": slug, "owner_email": email, "owner_full_name": name, "owner_password": "Password!123",
		})
		var p identity.ProvisionOrganizationResult
		_ = json.NewDecoder(r.Body).Decode(&p)
		l := doDocJSON(t, router, http.MethodPost, "/api/v1/auth/login", "", "", map[string]string{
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

	empRes := doDocJSON(t, router, http.MethodPost, "/api/v1/employees", tokenA, orgA, map[string]any{
		"employee_number": "EMP-1", "full_name": "Dev One", "work_email": "dev@alpha.test", "joining_date": "2026-01-01",
	})
	var empBody struct {
		Employee employee.EmployeeDTO `json:"employee"`
	}
	_ = json.NewDecoder(empRes.Body).Decode(&empBody)
	empA := empBody.Employee.ID.String()

	// 1. Disguised XSS script named test.jpg MUST be rejected by magic-byte validation
	badRes := doMultipartUpload(t, router, "/api/v1/employees/"+empA+"/documents", tokenA, orgA, "id_proof", "test.jpg", []byte("<script>alert('XSS')</script>"))
	if badRes.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for disguised script file, got %d %s", badRes.Code, badRes.Body.String())
	}

	// 2. Valid PDF upload succeeds
	pdfBytes := []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n%%EOF\n")
	upRes := doMultipartUpload(t, router, "/api/v1/employees/"+empA+"/documents", tokenA, orgA, "offer_letter", "../../evil.pdf", pdfBytes)
	if upRes.Code != http.StatusCreated {
		t.Fatalf("expected 201 for valid PDF upload, got %d %s", upRes.Code, upRes.Body.String())
	}
	var upBody struct {
		Document document.DocumentDTO `json:"document"`
	}
	_ = json.NewDecoder(upRes.Body).Decode(&upBody)
	if upBody.Document.ContentType != "application/pdf" || upBody.Document.OriginalFilename != "evil.pdf" {
		t.Fatalf("unexpected document metadata: %+v", upBody.Document)
	}
	docID := upBody.Document.ID.String()

	// 3. Download returns bytes with attachment + nosniff
	dlRes := doDocJSON(t, router, http.MethodGet, "/api/v1/documents/"+docID+"/download", tokenA, orgA, nil)
	if dlRes.Code != http.StatusOK || !bytes.Equal(dlRes.Body.Bytes(), pdfBytes) {
		t.Fatalf("download failed: %d", dlRes.Code)
	}
	if dlRes.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing nosniff header on download")
	}

	// 4. Cross-tenant isolation: Tenant B cannot list, download, or delete Tenant A's document
	if r := doDocJSON(t, router, http.MethodGet, "/api/v1/documents/"+docID+"/download", tokenB, orgB, nil); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for cross-tenant download, got %d", r.Code)
	}
	if r := doDocJSON(t, router, http.MethodDelete, "/api/v1/documents/"+docID, tokenB, orgB, nil); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for cross-tenant delete, got %d", r.Code)
	}

	// 5. Intra-tenant IDOR: an employee-role user cannot access another employee's documents
	invRes := doDocJSON(t, router, http.MethodPost, "/api/v1/memberships/invite", tokenA, orgA, map[string]string{
		"email": "emp2@alpha.test", "full_name": "Emp Two", "role": "employee",
	})
	var invBody identity.InviteMemberResult
	_ = json.NewDecoder(invRes.Body).Decode(&invBody)
	_ = doDocJSON(t, router, http.MethodPost, "/api/v1/invitations/accept", "", "", map[string]string{
		"token": invBody.InvitationToken, "password": "Emp2Pass!123",
	})
	emp2Login := doDocJSON(t, router, http.MethodPost, "/api/v1/auth/login", "", "", map[string]string{
		"email": "emp2@alpha.test", "password": "Emp2Pass!123",
	})
	var e2l struct {
		Tokens identity.TokenPair `json:"tokens"`
	}
	_ = json.NewDecoder(emp2Login.Body).Decode(&e2l)
	emp2Token := e2l.Tokens.AccessToken

	if r := doDocJSON(t, router, http.MethodGet, "/api/v1/employees/"+empA+"/documents", emp2Token, orgA, nil); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for employee listing another employee's docs, got %d", r.Code)
	}
	if r := doDocJSON(t, router, http.MethodGet, "/api/v1/documents/"+docID+"/download", emp2Token, orgA, nil); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for employee downloading another employee's doc, got %d", r.Code)
	}

	// 6. Delete in Tenant A removes record
	if r := doDocJSON(t, router, http.MethodDelete, "/api/v1/documents/"+docID, tokenA, orgA, nil); r.Code != http.StatusNoContent {
		t.Fatalf("delete document: %d", r.Code)
	}
	if r := doDocJSON(t, router, http.MethodGet, "/api/v1/documents/"+docID+"/download", tokenA, orgA, nil); r.Code != http.StatusNotFound {
		t.Fatalf("expected 404 after delete, got %d", r.Code)
	}
}
