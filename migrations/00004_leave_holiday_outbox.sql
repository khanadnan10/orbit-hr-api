-- +goose Up
CREATE TABLE leave_types (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id uuid NOT NULL REFERENCES organizations(id) ON DELETE RESTRICT,
    code text NOT NULL,
    name text NOT NULL,
    is_paid boolean NOT NULL DEFAULT true,
    allow_half_day boolean NOT NULL DEFAULT true,
    allow_negative_balance boolean NOT NULL DEFAULT false,
    max_days_per_year numeric(6,2) NOT NULL DEFAULT 0,
    exclude_weekends boolean NOT NULL DEFAULT true,
    exclude_holidays boolean NOT NULL DEFAULT true,
    is_active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (organization_id, code),
    UNIQUE (id, organization_id)
);

CREATE TABLE holidays (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id uuid NOT NULL REFERENCES organizations(id) ON DELETE RESTRICT,
    location_id uuid,
    holiday_date date NOT NULL,
    name text NOT NULL,
    is_optional boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (organization_id, holiday_date, name),
    FOREIGN KEY (location_id, organization_id) REFERENCES locations(id, organization_id) ON DELETE RESTRICT
);

CREATE INDEX idx_holidays_org_date ON holidays (organization_id, holiday_date);

CREATE TABLE leave_balances (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id uuid NOT NULL,
    employee_id uuid NOT NULL,
    leave_type_id uuid NOT NULL,
    year integer NOT NULL,
    available_days numeric(6,2) NOT NULL DEFAULT 0,
    pending_days numeric(6,2) NOT NULL DEFAULT 0,
    used_days numeric(6,2) NOT NULL DEFAULT 0,
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (organization_id, employee_id, leave_type_id, year),
    FOREIGN KEY (employee_id, organization_id) REFERENCES employees(id, organization_id) ON DELETE CASCADE,
    FOREIGN KEY (leave_type_id, organization_id) REFERENCES leave_types(id, organization_id) ON DELETE RESTRICT
);

CREATE TABLE leave_balance_ledger (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id uuid NOT NULL,
    employee_id uuid NOT NULL,
    leave_type_id uuid NOT NULL,
    year integer NOT NULL,
    entry_type text NOT NULL CHECK (entry_type IN ('grant', 'reserve', 'commit', 'release', 'adjustment')),
    delta_days numeric(6,2) NOT NULL,
    reference_type text NOT NULL DEFAULT '',
    reference_id text NOT NULL DEFAULT '',
    reason text NOT NULL DEFAULT '',
    actor_user_id uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (employee_id, organization_id) REFERENCES employees(id, organization_id) ON DELETE CASCADE,
    FOREIGN KEY (leave_type_id, organization_id) REFERENCES leave_types(id, organization_id) ON DELETE RESTRICT
);

CREATE INDEX idx_leave_ledger_org_emp ON leave_balance_ledger (organization_id, employee_id, created_at DESC);

CREATE TABLE leave_requests (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id uuid NOT NULL,
    employee_id uuid NOT NULL,
    leave_type_id uuid NOT NULL,
    start_date date NOT NULL,
    end_date date NOT NULL,
    is_half_day boolean NOT NULL DEFAULT false,
    days_count numeric(6,2) NOT NULL CHECK (days_count > 0),
    reason text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'cancelled')),
    idempotency_key text,
    decided_by_user_id uuid REFERENCES users(id) ON DELETE SET NULL,
    decided_at timestamptz,
    decision_reason text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (end_date >= start_date),
    FOREIGN KEY (employee_id, organization_id) REFERENCES employees(id, organization_id) ON DELETE CASCADE,
    FOREIGN KEY (leave_type_id, organization_id) REFERENCES leave_types(id, organization_id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX idx_leave_requests_idempotency
    ON leave_requests (organization_id, employee_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL;

CREATE INDEX idx_leave_requests_org_emp_status
    ON leave_requests (organization_id, employee_id, status, start_date, end_date);

CREATE TABLE outbox_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id uuid REFERENCES organizations(id) ON DELETE RESTRICT,
    event_type text NOT NULL,
    idempotency_key text NOT NULL UNIQUE,
    payload jsonb NOT NULL,
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'processing', 'completed', 'failed')),
    attempts integer NOT NULL DEFAULT 0,
    max_attempts integer NOT NULL DEFAULT 5,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    last_error text NOT NULL DEFAULT '',
    processed_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_outbox_pending ON outbox_events (status, next_attempt_at) WHERE status = 'pending';

-- +goose Down
DROP TABLE IF EXISTS outbox_events;
DROP TABLE IF EXISTS leave_requests;
DROP TABLE IF EXISTS leave_balance_ledger;
DROP TABLE IF EXISTS leave_balances;
DROP TABLE IF EXISTS holidays;
DROP TABLE IF EXISTS leave_types;
