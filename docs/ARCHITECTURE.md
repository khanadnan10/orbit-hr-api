# System Architecture

## 1. Architectural style

Use a modular monolith: one Go API deployment and one Go worker deployment from the same codebase. Modules own their business rules and data access boundaries. This is simpler to build and operate than microservices and can be split later if real scale or team boundaries justify it.

## 2. High-level context

```text
Flutter Employee App       React Organization Dashboard
          \                          /
           \                        /
                 Cloudflare
              DNS / WAF / TLS
                       |
                 Go REST API
                       |
        +--------------+--------------+
        |              |              |
     Identity       HR Modules     Platform SaaS
        |              |              |
        +--------------+--------------+
                       |
                 Neon PostgreSQL
                       |
              Transactional Outbox
                       |
                   Go Worker
                       |
             Email / Notifications

Go API ---------------- Cloudflare R2
              private object storage
```

The API is client-agnostic. The employee app and web dashboard are clients, not separate backends.

## 3. Runtime processes

### API process
- Serves HTTP requests.
- Authenticates callers.
- Resolves organization membership and permissions.
- Executes application services.
- Reads/writes PostgreSQL.
- Writes outbox events in the same transaction as important business changes.
- Streams or signs private object access only through authorization checks.

### Worker process
- Claims pending outbox events.
- Processes email/notification and other asynchronous tasks.
- Retries transient failures with bounded backoff.
- Records attempts and terminal failures.
- Uses idempotency keys so repeated delivery does not duplicate side effects.

Run the worker separately from the API even if both are deployed on one VPS. Do not make a worker a second independent source of business state.

## 4. Code organization

Create directories as needed; this is a target shape, not a mandate to create empty folders.

```text
cmd/
  api/
    main.go
  worker/
    main.go
  migrate/
    main.go

internal/
  app/
  platform/
    config/
    database/
    logger/
    security/
    http/
    storage/
    mail/
  middleware/
  modules/
    identity/
    tenancy/
    organization/
    employee/
    leave/
    attendance/
    audit/
    notification/
  jobs/

migrations/
queries/
generated/
api/
  openapi/
deployments/
  docker/
  caddy/
docs/
  decisions/
tests/
```

A module may contain:
```text
employee/
  domain/
  service/
  repository/
  transport/http/
```

Do not force every module into identical layers if that creates empty or artificial abstractions.

## 5. Dependency direction

- HTTP transport depends on application services.
- Application services depend on domain types and repository interfaces.
- Repository implementations depend on PostgreSQL/SQLC.
- Domain rules must not depend on HTTP, SQL drivers or Cloudflare.
- Cross-module interaction should use explicit service interfaces or well-defined application events, not arbitrary queries into another module's tables.
- Avoid circular imports.

## 6. HTTP

Use Go standard library `net/http` and `http.ServeMux` (Go 1.22+). Add middleware through explicit handler composition. Handlers translate HTTP input/output and call application services. They do not contain business logic or raw SQL.

## 7. Database

- Neon PostgreSQL is the primary source of truth.
- Use `pgx` for connectivity.
- Use SQLC for generated, typed query methods.
- Use Goose for schema migrations.
- Use transactions for operations spanning multiple records.
- Set bounded connection pool sizes and request timeouts.
- Use tenant-scoped unique constraints and indexes.
- Do not assume a Neon branch is a backup.

## 8. Object storage

Use Cloudflare R2 for private files when the document feature is implemented. Store object keys and metadata in PostgreSQL, not file bytes. Buckets remain private. The backend authorizes access and issues short-lived signed URLs. Validate content type and size, generate server-side object keys, and plan malware scanning before files are made available.

## 9. Caching

No cache is required for the first backend milestone. Add Valkey or another cache only after measurement shows a repeated read or latency bottleneck. Never use cache as the source of truth for HR records, leave balances or attendance.

## 10. Deployment

Initially:
- Cloudflare DNS/proxy as appropriate.
- One modest VPS running API, worker and Caddy in containers.
- Neon managed PostgreSQL.
- Cloudflare R2 for private objects when needed.
- Separate staging and production credentials and data.
- GitHub Actions for tests and image builds.

Do not expose PostgreSQL publicly to the internet if avoidable; use provider-supported secure connectivity and restricted credentials. Confirm Neon connection string mode, pooling behavior and provider guidance before production.

## 11. Future extraction

A module may be extracted only when there is a measurable reason: independent scaling, separate team ownership, distinct availability requirements or deployment isolation. Preserve module boundaries now; do not build distributed systems preemptively.
