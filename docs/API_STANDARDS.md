# API Standards

## 1. Base path and format

- Base path: `/api/v1`
- JSON request and response bodies.
- UTF-8.
- HTTPS in non-local environments.
- OpenAPI is the source of truth for public API contracts.

## 2. Resource naming

Use plural nouns:
- `/organizations`
- `/employees`
- `/departments`
- `/leave-requests`
- `/attendance-events`

Use HTTP methods consistently:
- GET: read
- POST: create or execute a non-idempotent command
- PATCH: partial update
- DELETE: deletion/deactivation where semantics are explicit

## 3. Authentication and organization context

Authentication identifies the user. Organization context selects the membership to authorize. A tenant identifier in a path/header is never sufficient authorization.

Use a consistent mechanism for organization selection and document it. Every request must verify active membership and permission or rely on a carefully designed, revocable authorization context.

## 4. Pagination and filtering

- All list endpoints are paginated.
- Enforce a default and maximum page size.
- Define stable sorting with a deterministic tie-breaker.
- Validate filter names and values.
- Do not expose arbitrary SQL ordering.
- Counts and aggregates must be tenant-scoped.

## 5. Errors

Use a stable envelope, for example:

```json
{
  "error": {
    "code": "EMPLOYEE_NOT_FOUND",
    "message": "Employee was not found.",
    "request_id": "..."
  }
}
```

Do not expose stack traces, SQL, internal hostnames or secrets. Error messages should not reveal whether another tenant owns a guessed identifier.

## 6. Idempotency

Use idempotency keys for operations where retries can cause duplicate business effects, such as leave submission, attendance check-in or payment actions. Store key, tenant/user scope, request fingerprint, status and result with a bounded retention policy.

## 7. Concurrency

For mutable resources, consider version fields or ETags/`If-Match` to prevent silent lost updates. Use database transactions and constraints for business invariants.

## 8. Security

- Validate request body size and schema.
- Validate path and query parameters.
- Apply rate limits.
- Avoid mass assignment; map allowed fields explicitly.
- Enforce field-level and object-level permissions.
- Do not return sensitive fields by default.
- Redact secrets and personal data from logs.

## 9. Initial endpoint groups

These are planned resources, not a claim that all endpoints exist:

```text
GET  /health
GET  /ready
GET  /api/v1/me
POST /api/v1/auth/login
POST /api/v1/auth/refresh
POST /api/v1/auth/logout
POST /api/v1/organizations
GET  /api/v1/organizations/{organizationID}
GET  /api/v1/employees
POST /api/v1/employees
GET  /api/v1/employees/{employeeID}
PATCH /api/v1/employees/{employeeID}
POST /api/v1/employees/{employeeID}/deactivate
GET  /api/v1/departments
POST /api/v1/departments
GET  /api/v1/designations
GET  /api/v1/locations
```

## 10. Versioning

Prefer additive compatible changes within v1. Breaking changes require a new API version or a planned migration. Document deprecation windows before removing fields or endpoints.
