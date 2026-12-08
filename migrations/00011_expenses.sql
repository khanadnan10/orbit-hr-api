-- +goose Up
ALTER TABLE employee_documents
    ADD CONSTRAINT uq_employee_documents_id_org UNIQUE (id, organization_id);

CREATE TABLE expense_claims (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id uuid NOT NULL,
    employee_id uuid NOT NULL,
    category text NOT NULL CHECK (category IN ('travel', 'meals', 'lodging', 'equipment', 'other')),
    amount numeric(12,2) NOT NULL CHECK (amount > 0),
    currency text NOT NULL DEFAULT 'INR',
    expense_date date NOT NULL,
    description text NOT NULL,
    receipt_document_id uuid,
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'reimbursed')),
    idempotency_key text,
    decided_by_user_id uuid REFERENCES users(id) ON DELETE SET NULL,
    decided_at timestamptz,
    decision_reason text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (employee_id, organization_id) REFERENCES employees(id, organization_id) ON DELETE CASCADE,
    FOREIGN KEY (receipt_document_id, organization_id) REFERENCES employee_documents(id, organization_id) ON DELETE SET NULL
);

CREATE UNIQUE INDEX idx_expense_claims_idempotency
    ON expense_claims (organization_id, employee_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL;

CREATE INDEX idx_expense_claims_org_emp_status
    ON expense_claims (organization_id, employee_id, status, created_at DESC);

-- +goose Down
DROP TABLE IF EXISTS expense_claims;
ALTER TABLE employee_documents DROP CONSTRAINT IF EXISTS uq_employee_documents_id_org;
