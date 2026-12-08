# Workforce HRMS — Backend-First Product & Engineering Pack

This repository pack is the working specification for a commercial, multi-tenant HRMS SaaS. It is designed for a solo developer building the backend first, with employee mobile and organization web clients added later.

## Product direction

Build a focused HRMS that small and mid-sized organizations can actually adopt. The initial product foundation covers:

1. SaaS tenant and organization onboarding
2. Identity, memberships, roles and permissions
3. Employee, department, designation and location management
4. Leave and holiday management
5. Attendance foundations
6. Auditability, notifications and background processing foundations

The backend must remain client-agnostic. Flutter, web and platform-admin clients consume the same versioned API, with platform-only operations separately authorized.

## Technology decisions

- Go
- Standard library `net/http` and `http.ServeMux` (Go 1.22+)
- Neon PostgreSQL
- `pgx`
- SQLC
- Goose migrations
- OpenAPI
- PostgreSQL transactional outbox + Go worker
- Cloudflare DNS/WAF/CDN as appropriate
- Cloudflare R2 for private object storage when document uploads are introduced
- Docker and Docker Compose for local development
- GitHub Actions for CI/CD
- VPS deployment initially; managed services where they reduce operational burden

Do not add Chi, Gin, Redis/Valkey, Kafka, Kubernetes, Elasticsearch, microservices, or a service mesh without a documented need.

## How to use this pack

1. Read `docs/PRD.md`.
2. Read `docs/ROADMAP.md` and `docs/ARCHITECTURE.md`.
3. Read the security and tenancy documents before implementing authentication or tenant-owned data.
4. Record material design changes as ADRs under `docs/decisions/`.
5. Read `AGENTS.md` before asking a coding agent to modify the repository.
6. For a task, load the relevant skill under `.agents/skills/` (and the equivalent Claude skill, if using Claude Code).
7. Implement one vertical slice at a time. Do not generate every planned module as empty scaffolding.

## Status and assumptions

This pack defines a proposed MVP, not a claim of legal, payroll or security compliance. Before commercial launch, validate applicable Indian privacy, employment, labour, tax and data-retention obligations with qualified professionals. Confirm current vendor pricing, service limits, data processing terms and dependency licences before production use.

## Initial completion criterion

The first backend milestone is complete when a company can be provisioned, an authorized admin can invite and manage employees, and automated tests demonstrate that one tenant cannot access another tenant's data.

## Quick start (local)

See [docs/LOCAL_DEV.md](docs/LOCAL_DEV.md) for the full step-by-step guide, `curl` smoke tests, and visual UIs:

```bash
make kiri-up       # PostgreSQL (:5432), Mailpit (:8025), Adminer (:8081), Swagger UI (:8082)
make migrate-up
BOOTSTRAP_EMAIL='ops@orbit.local' BOOTSTRAP_PASSWORD='OpsPassword!123' make bootstrap
make run-api       # Terminal 1 (:8080, /metrics, /health, /ready)
make run-worker    # Terminal 2 (outbox -> Mailpit)
make test-pg       # Full unit + PostgreSQL integration suite
```

Production hardening: [docs/RUNBOOK.md](docs/RUNBOOK.md), [deployments/sql/create_app_role.sql](deployments/sql/create_app_role.sql), [tests/load/smoke.js](tests/load/smoke.js), and [security/AUDIT_SUMMARY.md](security/AUDIT_SUMMARY.md).
