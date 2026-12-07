# Multi-Tenancy and Tenant Isolation

## 1. Default model

Start with one Neon PostgreSQL database and one shared schema. Tenant-owned tables carry a non-null `organization_id` (or a clearly defined tenant key). This is operationally simple and suitable for an early SaaS product when isolation is rigorously enforced.

A tenant represents a customer boundary. An organization is the HR/legal organization represented in the product. The initial product may use one organization per tenant; keep the distinction explicit so future customer structures are not accidentally constrained.

## 2. Identity model

- `users`: global login identity.
- `organizations`: customer organization.
- `memberships`: relationship between a user and an organization, including status and role assignment.
- `employees`: HR employee record; may optionally link to a user.
- Platform operators are represented separately or with a distinct platform authorization model.

A user may belong to multiple organizations. A user account is not the same thing as an employee record.

## 3. Tenant context

1. Authenticate the user.
2. Resolve the requested organization context.
3. Verify the user has an active membership in that organization.
4. Resolve permissions for the action.
5. Pass an immutable authorized tenant context into the service layer.
6. Repository methods require tenant context for tenant-owned data.

A request header or URL organization identifier can select a context, but never proves authorization. The server must validate membership on every request or use a safe, short-lived authorization context with appropriate revocation behavior.

## 4. Query rules

Every tenant-owned query must be scoped by organization/tenant key. Prefer repository method signatures that require the tenant ID:

```go
GetEmployee(ctx context.Context, organizationID, employeeID uuid.UUID)
ListEmployees(ctx context.Context, organizationID uuid.UUID, filter Filter)
```

Do not expose generic repository methods such as `GetByID(id)` for tenant-owned entities unless tenant scope is structurally guaranteed elsewhere.

## 5. Database constraints

Use composite constraints where appropriate:
- Unique employee number per organization.
- Unique organization slug globally if it is used as a public route identifier.
- Composite foreign keys to ensure referenced department/location/manager belongs to the same organization.
- Indexes beginning with organization ID for common tenant-scoped access patterns.

An application check alone is not enough for relationships that PostgreSQL can enforce.

## 6. Row-Level Security

RLS may be added as defense in depth after the transaction and connection-pool strategy is proven.

If enabled:
- Set tenant context transaction-locally, e.g. `SET LOCAL` or `set_config(..., true)`.
- Ensure every tenant query runs in the transaction that establishes context.
- Test pooled connection reuse to ensure context cannot leak.
- Use a non-superuser application role without `BYPASSRLS`.
- Evaluate `FORCE ROW LEVEL SECURITY`.
- Test migration/admin roles separately.
- Understand that table owners, superusers and roles with bypass privileges can bypass policies.

RLS does not replace application authorization, service-level checks or integration tests. Do not turn it on partially and assume the database is now safe.

## 7. Required security tests

For at least two tenants:
- Tenant A cannot list Tenant B records.
- Tenant A cannot fetch Tenant B record by guessed ID.
- Tenant A cannot update or delete Tenant B record.
- Tenant A cannot attach a Tenant B department, location or manager to an employee.
- Search, export, count and pagination do not leak other-tenant data.
- Background jobs cannot process an event under the wrong tenant.
- Signed file access cannot cross tenant boundaries.
- Suspended/revoked membership loses access as defined by policy.

## 8. Platform operations

Platform support access must be explicitly privileged, time-bounded where possible, justified, and audited. Do not create a hidden universal tenant bypass for ordinary support workflows.

## 9. Future options

If enterprise customers require stronger isolation, consider a dedicated database or dedicated deployment per tenant. Do not implement this until customer contracts, risk profile and operational capacity justify it.
