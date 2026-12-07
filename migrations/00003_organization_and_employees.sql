-- +goose Up
CREATE TABLE departments (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id uuid NOT NULL REFERENCES organizations(id) ON DELETE RESTRICT,
    name text NOT NULL,
    code text NOT NULL DEFAULT '',
    is_active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (organization_id, name),
    UNIQUE (id, organization_id)
);

CREATE TABLE designations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id uuid NOT NULL REFERENCES organizations(id) ON DELETE RESTRICT,
    name text NOT NULL,
    level integer NOT NULL DEFAULT 0,
    is_active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (organization_id, name),
    UNIQUE (id, organization_id)
);

CREATE TABLE locations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id uuid NOT NULL REFERENCES organizations(id) ON DELETE RESTRICT,
    name text NOT NULL,
    city text NOT NULL DEFAULT '',
    state text NOT NULL DEFAULT '',
    country text NOT NULL DEFAULT 'IN',
    timezone text NOT NULL DEFAULT 'Asia/Kolkata',
    is_active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (organization_id, name),
    UNIQUE (id, organization_id)
);

CREATE TABLE employees (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id uuid NOT NULL REFERENCES organizations(id) ON DELETE RESTRICT,
    user_id uuid REFERENCES users(id) ON DELETE SET NULL,
    employee_number text NOT NULL,
    full_name text NOT NULL,
    work_email text NOT NULL,
    phone text NOT NULL DEFAULT '',
    employment_status text NOT NULL DEFAULT 'active' CHECK (employment_status IN ('active', 'on_leave', 'deactivated')),
    joining_date date NOT NULL,
    deactivated_at timestamptz,
    department_id uuid,
    designation_id uuid,
    location_id uuid,
    reporting_manager_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (organization_id, employee_number),
    UNIQUE (id, organization_id),
    CHECK (reporting_manager_id IS NULL OR reporting_manager_id <> id),
    FOREIGN KEY (department_id, organization_id) REFERENCES departments(id, organization_id) ON DELETE RESTRICT,
    FOREIGN KEY (designation_id, organization_id) REFERENCES designations(id, organization_id) ON DELETE RESTRICT,
    FOREIGN KEY (location_id, organization_id) REFERENCES locations(id, organization_id) ON DELETE RESTRICT,
    FOREIGN KEY (reporting_manager_id, organization_id) REFERENCES employees(id, organization_id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX idx_employees_org_work_email ON employees (organization_id, lower(work_email));
CREATE INDEX idx_employees_org_status_created ON employees (organization_id, employment_status, created_at DESC, id DESC);
CREATE INDEX idx_employees_org_dept ON employees (organization_id, department_id);
CREATE INDEX idx_employees_org_manager ON employees (organization_id, reporting_manager_id);

CREATE TABLE employee_change_history (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id uuid NOT NULL,
    employee_id uuid NOT NULL,
    changed_by_user_id uuid REFERENCES users(id) ON DELETE SET NULL,
    field_name text NOT NULL,
    previous_value text NOT NULL DEFAULT '',
    new_value text NOT NULL DEFAULT '',
    reason text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (employee_id, organization_id) REFERENCES employees(id, organization_id) ON DELETE CASCADE
);

CREATE INDEX idx_employee_history_org_emp ON employee_change_history (organization_id, employee_id, created_at DESC);

-- +goose Down
DROP TABLE IF EXISTS employee_change_history;
DROP TABLE IF EXISTS employees;
DROP TABLE IF EXISTS locations;
DROP TABLE IF EXISTS designations;
DROP TABLE IF EXISTS departments;
