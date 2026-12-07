---
name: postgres-sqlc
description: Design PostgreSQL schemas, migrations and SQLC queries safely.
---

# PostgreSQL and SQLC Skill

- Write explicit SQL; avoid `SELECT *`.
- Use Goose migrations for every schema change.
- Never edit an already-applied migration in a shared environment.
- Include tenant ownership in tenant-owned tables and queries.
- Add composite foreign keys for same-tenant relationships where appropriate.
- Add tenant-scoped unique constraints.
- Use `timestamptz` for instants and explicit local-date/timezone semantics for HR calendar rules.
- Use `NUMERIC` plus currency code for money.
- Use transactions for multi-row invariants.
- Consider locks/constraints for concurrency-sensitive balances and approvals.
- Generate SQLC code; do not hand-edit generated files.
- Review query plans and add indexes based on measured access patterns.
- Test migrations from an empty database and test rollback/forward-fix strategy.
