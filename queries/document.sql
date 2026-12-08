-- name: CreateEmployeeDocument :one
INSERT INTO employee_documents (
    id, organization_id, employee_id, uploaded_by_user_id, document_type,
    original_filename, content_type, size_bytes, sha256_hex, storage_backend, object_key
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING id, organization_id, employee_id, uploaded_by_user_id, document_type,
          original_filename, content_type, size_bytes, sha256_hex, storage_backend, object_key, created_at;

-- name: GetEmployeeDocumentByID :one
SELECT id, organization_id, employee_id, uploaded_by_user_id, document_type,
       original_filename, content_type, size_bytes, sha256_hex, storage_backend, object_key, created_at
FROM employee_documents
WHERE organization_id = $1 AND id = $2;

-- name: ListEmployeeDocuments :many
SELECT id, organization_id, employee_id, uploaded_by_user_id, document_type,
       original_filename, content_type, size_bytes, sha256_hex, storage_backend, object_key, created_at
FROM employee_documents
WHERE organization_id = $1 AND employee_id = $2
ORDER BY created_at DESC, id DESC
LIMIT $3 OFFSET $4;

-- name: DeleteEmployeeDocument :one
DELETE FROM employee_documents
WHERE organization_id = $1 AND id = $2
RETURNING id, organization_id, employee_id, object_key;
