-- +goose Up
CREATE UNIQUE INDEX idx_employees_org_user
    ON employees (organization_id, user_id)
    WHERE user_id IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS idx_employees_org_user;
