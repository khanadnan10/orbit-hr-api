# GitHub Copilot Instructions

Follow the repository's `AGENTS.md` as the primary engineering instruction file.

Before changing backend code, consult:
- `docs/PRD.md`
- `docs/ARCHITECTURE.md`
- `docs/MULTI_TENANCY.md`
- `docs/SECURITY.md`
- The relevant skill in `.agents/skills/`

Use Go `net/http`, Neon PostgreSQL, pgx, SQLC and Goose. Keep the backend a modular monolith. Tenant isolation, authorization, migrations and tests are mandatory. Do not add frameworks or infrastructure without a concrete reason and an ADR.
