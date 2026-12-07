# Backend Roadmap and Delivery Gates

## Delivery strategy

Work in vertical slices. Each slice includes schema, migration, repository/query layer, service rules, HTTP endpoint, OpenAPI, tests, logs and authorization. Do not build a large collection of disconnected CRUD endpoints.

## Stage 0 — Product and architecture baseline

Deliver:
- PRD approved.
- Domain glossary and role matrix.
- Data classification and threat model.
- Architecture and tenancy decisions recorded.
- Initial API conventions.

Gate: scope and invariants are explicit.

## Stage 1 — Service foundation

Deliver:
- Go module and application entry point.
- Configuration validation.
- `net/http` server and `ServeMux`.
- Middleware: request ID, recovery, access logging, security headers and timeouts.
- Structured logging.
- PostgreSQL connection pool.
- Goose migration runner.
- Health/readiness endpoints.
- Dockerfile and local Compose.
- CI format/test/build workflow.

Gate: clean clone can run locally and CI can build/test it.

## Stage 2 — Identity and tenant boundary

Deliver:
- Users, organizations, memberships, roles, permissions and sessions.
- Password hashing and token lifecycle.
- Invitation and activation.
- Tenant context resolution.
- Authorization middleware/service checks.
- Audit foundation.
- Cross-tenant integration tests.

Gate: tenant isolation tests pass for read and write paths. Do not proceed to broad HR CRUD before this gate.

## Stage 3 — Organization and employee core

Deliver:
- Organization profile/settings.
- Departments, designations and locations.
- Employee profile and employment status.
- Employee search, filters and pagination.
- Reporting manager relationship.
- Change history for important fields.
- Employee invitation flow.

Gate: a pilot organization can manage its employee directory safely.

## Stage 4 — Leave and holiday

Deliver:
- Leave types and policies.
- Holidays.
- Leave applications.
- Approval actions.
- Balance accounting and ledger.
- Concurrency/idempotency tests.
- Outbox notifications.

Gate: concurrent requests cannot corrupt balances or produce duplicate approvals.

## Stage 5 — Attendance

Deliver:
- Attendance events and daily records.
- Timezone and shift policy foundations.
- Check-in/check-out.
- Regularization and approval.
- Idempotency and audit.
- Reports/export.

Gate: tests cover midnight boundaries, timezone conversions, repeated requests and concurrent updates.

## Stage 6 — Pilot hardening

Deliver:
- Staging deployment.
- Secrets management.
- Backup and restore drill.
- Monitoring and alerting.
- Rate limiting.
- Dependency and container scanning.
- Data export/offboarding path.
- Operational runbooks.
- Load test at an agreed pilot scale.

Gate: a real pilot can be onboarded with documented support and recovery procedures.

## Stage 7 — Commercial readiness

Deliver after customer validation:
- Billing and subscription lifecycle.
- Plans and entitlements.
- Platform admin workflows.
- Customer support access with audit.
- Terms/privacy/data processing documentation.
- Incident response and vulnerability process.
- Defined RPO/RTO and service commitments.

## Suggested solo-developer cadence

Use one- to two-week milestones, not a rigid calendar estimate. Reserve time for learning Go, testing, debugging and documentation. A milestone is done only when its gate passes.

## Definition of done

A feature is done when:
- Requirements and acceptance criteria are satisfied.
- Authorization and tenant isolation are enforced.
- Input validation and error behavior are documented.
- Migration and SQL queries are included.
- Unit and integration tests pass.
- OpenAPI is updated.
- Logs contain useful metadata but no sensitive data.
- Failure and retry behavior is understood.
- Operational impact and rollback/forward-fix are documented.
