-- +goose Up
ALTER TABLE leave_balances
    ADD CONSTRAINT chk_leave_balances_non_negative
    CHECK (pending_days >= 0 AND used_days >= 0);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION prevent_append_only_mutation()
RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION '% is append-only: % is not permitted', TG_TABLE_NAME, TG_OP;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER trg_audit_logs_append_only
    BEFORE UPDATE OR DELETE ON audit_logs
    FOR EACH ROW EXECUTE FUNCTION prevent_append_only_mutation();

CREATE TRIGGER trg_leave_balance_ledger_append_only
    BEFORE UPDATE OR DELETE ON leave_balance_ledger
    FOR EACH ROW EXECUTE FUNCTION prevent_append_only_mutation();

-- +goose Down
DROP TRIGGER IF EXISTS trg_leave_balance_ledger_append_only ON leave_balance_ledger;
DROP TRIGGER IF EXISTS trg_audit_logs_append_only ON audit_logs;
DROP FUNCTION IF EXISTS prevent_append_only_mutation();
ALTER TABLE leave_balances DROP CONSTRAINT IF EXISTS chk_leave_balances_non_negative;
