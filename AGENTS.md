# Instructions for AI Coding Agents

## Mission

Build a commercial, multi-tenant HRMS backend in Go. Treat employee, salary, attendance and identity data as sensitive business data. Optimize for correctness, maintainability and a solo developer's ability to operate the system.

## Mandatory rules

1. Read `docs/PRD.md`, `docs/ARCHITECTURE.md`, `docs/SECURITY.md` and `docs/MULTI_TENANCY.md` before changing foundational code.
2. Use Go standard library `net/http` and `http.ServeMux`. Do not add a router dependency unless an ADR explains the concrete limitation.
3. Use PostgreSQL as the source of truth. Use `pgx`, SQLC and Goose.
4. Build a modular monolith. Do not create microservices.
5. Tenant identity must come from authenticated, authorized membership context—not an untrusted tenant ID supplied by a client.
6. Every tenant-owned read and write must be tenant-scoped. Add cross-tenant tests for every new tenant-owned resource.
7. Keep HTTP handlers thin. Business rules belong in application/service code.
8. Use transactions for multi-record business operations. Use an outbox record in the same transaction for important asynchronous side effects.
9. Use UTC instants for timestamps and preserve IANA time-zone identifiers for local business-calendar rules.
10. Use decimal/NUMERIC representations for money. Never use floating point for monetary values.
11. Use migrations for every schema change. Never modify production schema manually.
12. Never log passwords, tokens, secrets, full identity documents, salary data or unnecessary personal data.
13. Do not invent business rules. If requirements are ambiguous, document the assumption or ask one focused question.
14. Do not claim compliance or production readiness solely because tests pass.
15. Avoid speculative abstractions and empty module scaffolding.

## Engineering workflow

For each task:

1. Identify the relevant PRD requirement and acceptance criteria.
2. Read the relevant skill file(s).
3. Inspect existing code before changing it.
4. State a short implementation plan.
5. Make the smallest complete vertical change.
6. Add/update migrations, SQLC queries, tests and OpenAPI as needed.
7. Run formatting, linting, unit tests and relevant integration/security tests.
8. Summarize files changed, behavior, commands run, known gaps and migration impact.

## Code conventions

- Prefer explicit, boring Go over clever abstractions.
- Use `context.Context` for request-scoped operations and database calls.
- Propagate errors with useful context; do not silently discard errors.
- Avoid global mutable state.
- Use dependency injection through constructors and explicit structs.
- Validate input at the boundary and enforce invariants in the service/domain layer.
- Return stable, documented API error codes.
- Use structured logs with request/correlation IDs.
- Keep packages cohesive and avoid import cycles.
- Do not expose database row structs directly as API response models.

## Dependency policy

Before adding a dependency, explain:
- Which concrete problem it solves
- Why the standard library or existing stack is insufficient
- Licence and maintenance status
- Operational and security impact

Prefer well-maintained, permissively licensed dependencies. Pin versions and review major upgrades.

## Do not

- Add Kubernetes, Kafka, Redis, GraphQL, microservices or event sourcing by default.
- put SQL in HTTP handlers.
- trust client-supplied `organization_id` for authorization.
- return stack traces or raw database errors to clients.
- put secrets in source control, test fixtures or logs.
- write tests that only assert HTTP 200 without checking tenant boundaries and business outcomes.
