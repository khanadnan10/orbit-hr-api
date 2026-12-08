-- +goose Up
CREATE TABLE salary_structures (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id uuid NOT NULL,
    employee_id uuid NOT NULL,
    currency text NOT NULL DEFAULT 'INR',
    basic_amount numeric(12,2) NOT NULL CHECK (basic_amount >= 0),
    hra_amount numeric(12,2) NOT NULL DEFAULT 0 CHECK (hra_amount >= 0),
    allowances_amount numeric(12,2) NOT NULL DEFAULT 0 CHECK (allowances_amount >= 0),
    deductions_amount numeric(12,2) NOT NULL DEFAULT 0 CHECK (deductions_amount >= 0),
    effective_from date NOT NULL,
    is_active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (employee_id, organization_id) REFERENCES employees(id, organization_id) ON DELETE CASCADE
);

CREATE INDEX idx_salary_structures_org_emp ON salary_structures (organization_id, employee_id, is_active);

CREATE TABLE payroll_runs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id uuid NOT NULL REFERENCES organizations(id) ON DELETE RESTRICT,
    year integer NOT NULL CHECK (year >= 2000 AND year <= 2100),
    month integer NOT NULL CHECK (month >= 1 AND month <= 12),
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'finalized')),
    finalized_by_user_id uuid REFERENCES users(id) ON DELETE SET NULL,
    finalized_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (organization_id, year, month),
    UNIQUE (id, organization_id)
);

CREATE TABLE payslips (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id uuid NOT NULL,
    payroll_run_id uuid NOT NULL,
    employee_id uuid NOT NULL,
    currency text NOT NULL,
    gross_amount numeric(12,2) NOT NULL CHECK (gross_amount >= 0),
    deductions_amount numeric(12,2) NOT NULL CHECK (deductions_amount >= 0),
    net_amount numeric(12,2) NOT NULL CHECK (net_amount >= 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (organization_id, payroll_run_id, employee_id),
    FOREIGN KEY (payroll_run_id, organization_id) REFERENCES payroll_runs(id, organization_id) ON DELETE CASCADE,
    FOREIGN KEY (employee_id, organization_id) REFERENCES employees(id, organization_id) ON DELETE CASCADE
);

CREATE INDEX idx_payslips_org_emp ON payslips (organization_id, employee_id, created_at DESC);

-- +goose Down
DROP TABLE IF EXISTS payslips;
DROP TABLE IF EXISTS payroll_runs;
DROP TABLE IF EXISTS salary_structures;
