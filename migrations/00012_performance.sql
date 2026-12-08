-- +goose Up
CREATE TABLE review_cycles (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id uuid NOT NULL REFERENCES organizations(id) ON DELETE RESTRICT,
    name text NOT NULL,
    start_date date NOT NULL,
    end_date date NOT NULL,
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('draft', 'active', 'closed')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (end_date >= start_date),
    UNIQUE (organization_id, name),
    UNIQUE (id, organization_id)
);

CREATE TABLE performance_goals (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id uuid NOT NULL,
    review_cycle_id uuid NOT NULL,
    employee_id uuid NOT NULL,
    title text NOT NULL,
    description text NOT NULL DEFAULT '',
    weight_percent integer NOT NULL DEFAULT 100 CHECK (weight_percent > 0 AND weight_percent <= 100),
    progress_percent integer NOT NULL DEFAULT 0 CHECK (progress_percent >= 0 AND progress_percent <= 100),
    status text NOT NULL DEFAULT 'in_progress' CHECK (status IN ('in_progress', 'completed', 'cancelled')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (review_cycle_id, organization_id) REFERENCES review_cycles(id, organization_id) ON DELETE CASCADE,
    FOREIGN KEY (employee_id, organization_id) REFERENCES employees(id, organization_id) ON DELETE CASCADE
);

CREATE INDEX idx_performance_goals_org_emp ON performance_goals (organization_id, employee_id, created_at DESC);

CREATE TABLE performance_reviews (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id uuid NOT NULL,
    review_cycle_id uuid NOT NULL,
    employee_id uuid NOT NULL,
    self_rating integer CHECK (self_rating IS NULL OR (self_rating >= 1 AND self_rating <= 5)),
    self_comment text NOT NULL DEFAULT '',
    self_submitted_at timestamptz,
    manager_rating integer CHECK (manager_rating IS NULL OR (manager_rating >= 1 AND manager_rating <= 5)),
    manager_comment text NOT NULL DEFAULT '',
    reviewed_by_user_id uuid REFERENCES users(id) ON DELETE SET NULL,
    manager_submitted_at timestamptz,
    status text NOT NULL DEFAULT 'pending_self' CHECK (status IN ('pending_self', 'pending_manager', 'completed')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (organization_id, review_cycle_id, employee_id),
    FOREIGN KEY (review_cycle_id, organization_id) REFERENCES review_cycles(id, organization_id) ON DELETE CASCADE,
    FOREIGN KEY (employee_id, organization_id) REFERENCES employees(id, organization_id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE IF EXISTS performance_reviews;
DROP TABLE IF EXISTS performance_goals;
DROP TABLE IF EXISTS review_cycles;
