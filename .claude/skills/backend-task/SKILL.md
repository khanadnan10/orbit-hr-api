---
name: backend-task
description: Implement one complete backend feature slice in the Go HRMS modular monolith.
---

# Backend Task Skill

Before coding:
1. Read `AGENTS.md`.
2. Identify the PRD requirement and acceptance criteria.
3. Inspect existing packages and conventions.
4. Read relevant architecture, tenancy, security and API docs.
5. State a concise implementation plan.

Implementation:
1. Define or update domain types and invariants.
2. Add Goose migration if schema changes.
3. Add SQLC query definitions and regenerate code.
4. Implement repository methods with explicit tenant scope.
5. Implement application service and authorization rules.
6. Implement thin `net/http` handler and route.
7. Update OpenAPI.
8. Add unit, integration, HTTP and cross-tenant tests as applicable.
9. Add structured logging without sensitive payloads.

Completion:
- Run gofmt, go vet, unit and relevant integration tests.
- Explain migration and deployment implications.
- Report incomplete acceptance criteria honestly.
- Do not add unrelated dependencies or scaffolding.
