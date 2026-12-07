-- +goose Up
CREATE TABLE attendance_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id uuid NOT NULL,
    employee_id uuid NOT NULL,
    event_type text NOT NULL CHECK (event_type IN ('check_in', 'check_out')),
    occurred_at timestamptz NOT NULL,
    attendance_date date NOT NULL,
    timezone text NOT NULL,
    source text NOT NULL DEFAULT 'api' CHECK (source IN ('api', 'mobile', 'web', 'regularization')),
    idempotency_key text,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (employee_id, organization_id) REFERENCES employees(id, organization_id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX idx_attendance_events_idempotency
    ON attendance_events (organization_id, employee_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL;

CREATE INDEX idx_attendance_events_org_emp_date
    ON attendance_events (organization_id, employee_id, attendance_date, occurred_at);

CREATE TABLE attendance_days (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id uuid NOT NULL,
    employee_id uuid NOT NULL,
    attendance_date date NOT NULL,
    timezone text NOT NULL,
    first_check_in_at timestamptz,
    last_check_out_at timestamptz,
    worked_minutes integer NOT NULL DEFAULT 0,
    status text NOT NULL DEFAULT 'incomplete' CHECK (status IN ('present', 'incomplete', 'regularized')),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (organization_id, employee_id, attendance_date),
    FOREIGN KEY (employee_id, organization_id) REFERENCES employees(id, organization_id) ON DELETE CASCADE
);

CREATE TABLE attendance_corrections (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id uuid NOT NULL,
    employee_id uuid NOT NULL,
    attendance_date date NOT NULL,
    requested_check_in_at timestamptz,
    requested_check_out_at timestamptz,
    reason text NOT NULL,
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected')),
    decided_by_user_id uuid REFERENCES users(id) ON DELETE SET NULL,
    decided_at timestamptz,
    decision_reason text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (employee_id, organization_id) REFERENCES employees(id, organization_id) ON DELETE CASCADE
);

CREATE INDEX idx_attendance_corrections_org_status
    ON attendance_corrections (organization_id, status, created_at DESC);

-- +goose Down
DROP TABLE IF EXISTS attendance_corrections;
DROP TABLE IF EXISTS attendance_days;
DROP TABLE IF EXISTS attendance_events;
