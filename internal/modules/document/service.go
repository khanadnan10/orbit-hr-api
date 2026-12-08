package document

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/khanadnan10/orbit-hr-api/generated/db"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/audit"
	"github.com/khanadnan10/orbit-hr-api/internal/modules/tenancy"
	"github.com/khanadnan10/orbit-hr-api/internal/platform/storage"
)

const MaxUploadBytes = 5 << 20 // 5 MiB

var (
	ErrForbidden  = errors.New("forbidden")
	ErrValidation = errors.New("validation failed")
	ErrNotFound   = errors.New("document not found")
)

type DocumentDTO struct {
	ID               uuid.UUID `json:"id"`
	OrganizationID   uuid.UUID `json:"organization_id"`
	EmployeeID       uuid.UUID `json:"employee_id"`
	DocumentType     string    `json:"document_type"`
	OriginalFilename string    `json:"original_filename"`
	ContentType      string    `json:"content_type"`
	SizeBytes        int64     `json:"size_bytes"`
	SHA256           string    `json:"sha256"`
	StorageBackend   string    `json:"storage_backend"`
	CreatedAt        time.Time `json:"created_at"`
}

type Service struct {
	pool    *pgxpool.Pool
	queries *db.Queries
	store   storage.Store
	audit   *audit.Recorder
}

func NewService(pool *pgxpool.Pool, store storage.Store, auditRecorder *audit.Recorder) *Service {
	return &Service{
		pool:    pool,
		queries: db.New(pool),
		store:   store,
		audit:   auditRecorder,
	}
}

// DetectAllowedContentType validates file size and detects MIME type strictly from magic bytes.
func DetectAllowedContentType(data []byte) (string, error) {
	if len(data) == 0 {
		return "", fmt.Errorf("%w: file is empty", ErrValidation)
	}
	if len(data) > MaxUploadBytes {
		return "", fmt.Errorf("%w: file exceeds 5 MiB limit", ErrValidation)
	}

	// Explicit PDF magic bytes check
	if len(data) >= 5 && bytes.Equal(data[:5], []byte("%PDF-")) {
		return "application/pdf", nil
	}

	detected := http.DetectContentType(data)
	switch detected {
	case "image/png", "image/jpeg":
		return detected, nil
	default:
		return "", fmt.Errorf("%w: unsupported file type %q (allowed: pdf, png, jpeg)", ErrValidation, detected)
	}
}

type UploadInput struct {
	EmployeeID   uuid.UUID
	DocumentType string
	Filename     string
	Data         []byte
}

func (s *Service) Upload(ctx context.Context, tc tenancy.TenantContext, in UploadInput) (DocumentDTO, error) {
	if !tc.HasPermission(tenancy.PermDocumentWrite) {
		return DocumentDTO{}, ErrForbidden
	}
	if err := s.requireSelfOrPrivileged(ctx, tc, in.EmployeeID); err != nil {
		return DocumentDTO{}, err
	}

	switch in.DocumentType {
	case "id_proof", "offer_letter", "tax_form", "certificate", "other":
	default:
		return DocumentDTO{}, fmt.Errorf("%w: invalid document_type", ErrValidation)
	}

	contentType, err := DetectAllowedContentType(in.Data)
	if err != nil {
		return DocumentDTO{}, err
	}

	docID := uuid.New()
	objectKey := fmt.Sprintf("org/%s/emp/%s/%s", tc.OrganizationID, in.EmployeeID, docID)
	sum := sha256.Sum256(in.Data)
	shaHex := hex.EncodeToString(sum[:])

	cleanName := filepath.Base(strings.TrimSpace(in.Filename))
	if cleanName == "" || cleanName == "." {
		cleanName = docID.String()
	}

	if err := s.store.Put(ctx, objectKey, in.Data); err != nil {
		return DocumentDTO{}, fmt.Errorf("store object: %w", err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		_ = s.store.Delete(ctx, objectKey)
		return DocumentDTO{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	row, err := qtx.CreateEmployeeDocument(ctx, db.CreateEmployeeDocumentParams{
		ID:               docID,
		OrganizationID:   tc.OrganizationID,
		EmployeeID:       in.EmployeeID,
		UploadedByUserID: pgtype.UUID{Bytes: tc.UserID, Valid: true},
		DocumentType:     in.DocumentType,
		OriginalFilename: cleanName,
		ContentType:      contentType,
		SizeBytes:        int64(len(in.Data)),
		Sha256Hex:        shaHex,
		StorageBackend:   s.store.Backend(),
		ObjectKey:        objectKey,
	})
	if err != nil {
		_ = s.store.Delete(ctx, objectKey)
		return DocumentDTO{}, mapDBErr(err)
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &tc.OrganizationID,
		ActorUserID:    &tc.UserID,
		Action:         "document.uploaded",
		ResourceType:   "employee_document",
		ResourceID:     row.ID.String(),
		Metadata: map[string]any{
			"employee_id":   in.EmployeeID.String(),
			"document_type": in.DocumentType,
			"content_type":  contentType,
		},
	}); err != nil {
		_ = s.store.Delete(ctx, objectKey)
		return DocumentDTO{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		_ = s.store.Delete(ctx, objectKey)
		return DocumentDTO{}, fmt.Errorf("commit tx: %w", err)
	}
	return toDTO(row), nil
}

func (s *Service) ListByEmployee(ctx context.Context, tc tenancy.TenantContext, empID uuid.UUID, limit, offset int32) ([]DocumentDTO, error) {
	if !tc.HasPermission(tenancy.PermDocumentRead) {
		return nil, ErrForbidden
	}
	if err := s.requireSelfOrPrivileged(ctx, tc, empID); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}

	rows, err := s.queries.ListEmployeeDocuments(ctx, db.ListEmployeeDocumentsParams{
		OrganizationID: tc.OrganizationID,
		EmployeeID:     empID,
		Limit:          limit,
		Offset:         offset,
	})
	if err != nil {
		return nil, err
	}
	out := make([]DocumentDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, toDTO(r))
	}
	return out, nil
}

func (s *Service) Download(ctx context.Context, tc tenancy.TenantContext, docID uuid.UUID) (DocumentDTO, []byte, error) {
	if !tc.HasPermission(tenancy.PermDocumentRead) {
		return DocumentDTO{}, nil, ErrForbidden
	}
	row, err := s.queries.GetEmployeeDocumentByID(ctx, db.GetEmployeeDocumentByIDParams{
		OrganizationID: tc.OrganizationID,
		ID:             docID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return DocumentDTO{}, nil, ErrNotFound
		}
		return DocumentDTO{}, nil, err
	}
	if err := s.requireSelfOrPrivileged(ctx, tc, row.EmployeeID); err != nil {
		return DocumentDTO{}, nil, err
	}

	data, err := s.store.Get(ctx, row.ObjectKey)
	if err != nil {
		return DocumentDTO{}, nil, fmt.Errorf("read stored object: %w", err)
	}
	return toDTO(row), data, nil
}

func (s *Service) Delete(ctx context.Context, tc tenancy.TenantContext, docID uuid.UUID) error {
	if !tc.HasPermission(tenancy.PermDocumentWrite) {
		return ErrForbidden
	}

	existing, err := s.queries.GetEmployeeDocumentByID(ctx, db.GetEmployeeDocumentByIDParams{
		OrganizationID: tc.OrganizationID,
		ID:             docID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if err := s.requireSelfOrPrivileged(ctx, tc, existing.EmployeeID); err != nil {
		return err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	qtx := s.queries.WithTx(tx)
	deleted, err := qtx.DeleteEmployeeDocument(ctx, db.DeleteEmployeeDocumentParams{
		OrganizationID: tc.OrganizationID,
		ID:             docID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}

	if err := s.audit.Record(ctx, qtx, audit.Entry{
		OrganizationID: &tc.OrganizationID,
		ActorUserID:    &tc.UserID,
		Action:         "document.deleted",
		ResourceType:   "employee_document",
		ResourceID:     docID.String(),
	}); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return err
	}
	_ = s.store.Delete(ctx, deleted.ObjectKey)
	return nil
}

func (s *Service) requireSelfOrPrivileged(ctx context.Context, tc tenancy.TenantContext, targetEmployeeID uuid.UUID) error {
	if tc.Role != tenancy.RoleEmployee {
		return nil
	}
	myEmp, err := s.queries.GetEmployeeByUserID(ctx, db.GetEmployeeByUserIDParams{
		OrganizationID: tc.OrganizationID,
		UserID:         pgtype.UUID{Bytes: tc.UserID, Valid: true},
	})
	if err != nil || myEmp.ID != targetEmployeeID {
		return ErrForbidden
	}
	return nil
}

func mapDBErr(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (pgErr.Code == "23503" || pgErr.Code == "23514") {
		return fmt.Errorf("%w: invalid employee reference or constraint", ErrValidation)
	}
	return err
}

func toDTO(d db.EmployeeDocument) DocumentDTO {
	return DocumentDTO{
		ID:               d.ID,
		OrganizationID:   d.OrganizationID,
		EmployeeID:       d.EmployeeID,
		DocumentType:     d.DocumentType,
		OriginalFilename: d.OriginalFilename,
		ContentType:      d.ContentType,
		SizeBytes:        d.SizeBytes,
		SHA256:           d.Sha256Hex,
		StorageBackend:   d.StorageBackend,
		CreatedAt:        d.CreatedAt,
	}
}
