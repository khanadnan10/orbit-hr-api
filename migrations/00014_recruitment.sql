-- +goose Up
CREATE TABLE job_postings (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id uuid NOT NULL REFERENCES organizations(id) ON DELETE RESTRICT,
    title text NOT NULL,
    department_id uuid,
    location_id uuid,
    employment_type text NOT NULL DEFAULT 'full_time' CHECK (employment_type IN ('full_time', 'part_time', 'contract', 'intern')),
    status text NOT NULL DEFAULT 'open' CHECK (status IN ('draft', 'open', 'closed')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, organization_id),
    FOREIGN KEY (department_id, organization_id) REFERENCES departments(id, organization_id) ON DELETE RESTRICT,
    FOREIGN KEY (location_id, organization_id) REFERENCES locations(id, organization_id) ON DELETE RESTRICT
);

CREATE TABLE candidates (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id uuid NOT NULL,
    job_posting_id uuid NOT NULL,
    full_name text NOT NULL,
    email text NOT NULL,
    phone text NOT NULL DEFAULT '',
    stage text NOT NULL DEFAULT 'applied' CHECK (stage IN ('applied', 'screening', 'interview', 'offered', 'hired', 'rejected')),
    hired_employee_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (organization_id, job_posting_id, email),
    FOREIGN KEY (job_posting_id, organization_id) REFERENCES job_postings(id, organization_id) ON DELETE CASCADE,
    FOREIGN KEY (hired_employee_id, organization_id) REFERENCES employees(id, organization_id) ON DELETE SET NULL
);

CREATE INDEX idx_candidates_org_job_stage ON candidates (organization_id, job_posting_id, stage);

-- +goose Down
DROP TABLE IF EXISTS candidates;
DROP TABLE IF EXISTS job_postings;
