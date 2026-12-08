-- +goose Up
CREATE TABLE employee_documents (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id uuid NOT NULL,
    employee_id uuid NOT NULL,
    uploaded_by_user_id uuid REFERENCES users(id) ON DELETE SET NULL,
    document_type text NOT NULL CHECK (document_type IN ('id_proof', 'offer_letter', 'tax_form', 'certificate', 'other')),
    original_filename text NOT NULL,
    content_type text NOT NULL,
    size_bytes bigint NOT NULL CHECK (size_bytes > 0),
    sha256_hex text NOT NULL,
    storage_backend text NOT NULL CHECK (storage_backend IN ('local', 'r2')),
    object_key text NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (employee_id, organization_id) REFERENCES employees(id, organization_id) ON DELETE CASCADE
);

CREATE INDEX idx_employee_documents_org_emp
    ON employee_documents (organization_id, employee_id, created_at DESC);

-- +goose Down
DROP TABLE IF EXISTS employee_documents;
