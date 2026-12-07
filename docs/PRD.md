# Product Requirements Document — Workforce HRMS SaaS

- Status: Draft baseline
- Product type: Commercial multi-tenant SaaS
- Initial implementation: Backend first
- Initial market assumption: Small and mid-sized organizations, initially India-focused
- Primary clients: Employee mobile app, organization web dashboard, platform operations dashboard

## 1. Product summary

Workforce is a cloud HRMS intended to help organizations manage employee records and essential workforce operations through a simpler, dependable experience. The product will not attempt to reproduce every feature of established HR platforms in its first release.

The backend is the product foundation. It must support multiple independent customer organizations, enforce strict tenant isolation, expose documented APIs and support multiple client applications without embedding client-specific logic.

## 2. Problem and opportunity

Many organizations need a reliable way to maintain employee information, manage leave and attendance, and give employees visibility into their own HR information. Existing systems can be feature-heavy or operationally cumbersome for smaller teams.

The product hypothesis is that a focused, easy-to-onboard HRMS with clear workflows and a good employee experience can serve an underserved segment. This hypothesis must be validated through customer interviews and pilot usage; it is not yet proven.

## 3. Product principles

- Simple workflows over feature count.
- Correctness and trust over shipping speed.
- Tenant isolation is a release blocker, not an enhancement.
- Employee data belongs to the customer organization and must be exportable.
- API-first and client-agnostic.
- Audit important administrative actions.
- Build only what the next validated release needs.
- Avoid vendor lock-in where reasonable, without rejecting useful managed services.

## 4. Users and actors

### Platform operator
Internal operator responsible for customer lifecycle, platform health, plans and support. Platform access is highly privileged and must be separately authorized and audited.

### Organization owner / organization admin
Creates or configures an organization, manages organization settings, invites HR administrators and manages access.

### HR administrator
Maintains employee records, departments, designations, locations, policies and operational HR data.

### Manager
Views authorized reporting-team information and acts on assigned approvals.

### Employee
Views their own profile and permitted organization information, applies for leave, views attendance and receives notifications.

A person may have memberships in multiple organizations. A platform operator is not automatically an organization administrator.

## 5. Product surfaces

1. Employee Flutter app (Android/iOS): employee self-service.
2. Organization web dashboard: HR, managers and organization admins.
3. Platform admin web dashboard: internal SaaS operations.

The first implementation phase is backend-only. API contracts must not assume Flutter or React.

## 6. MVP scope

### P0 — Required for first pilot

- Tenant/organization provisioning.
- User identity and secure authentication.
- Organization memberships.
- Role and permission enforcement.
- Employee invitation and activation.
- Employee directory and profile management.
- Department, designation and location management.
- Audit trail for sensitive administrative changes.
- Tenant-scoped search, filtering and pagination.
- Health, readiness, structured logging and request IDs.
- Database migrations and automated tests.
- Staging deployment and backup/restore procedure.

### P1 — Required for useful HR pilot

- Leave types and policies.
- Holiday calendar.
- Leave application, cancellation and approval.
- Leave balance ledger or otherwise auditable balance accounting.
- Attendance check-in/check-out.
- Attendance history and regularization workflow.
- Background notifications through a transactional outbox.
- Basic employee data export.

### P2 — Later releases

- Document storage using private Cloudflare R2 buckets.
- Expense management.
- Payroll and statutory calculations.
- Performance management.
- Recruitment and onboarding workflows.
- Advanced reporting and integrations.
- Subscription billing automation and usage metering.

Do not implement P2 features during P0 unless a real pilot customer requires them and the scope is explicitly re-approved.

## 7. Backend functional requirements

### 7.1 Tenant and organization lifecycle

- Create a tenant and its initial organization owner through a controlled provisioning flow.
- Store organization legal/display name, slug, primary timezone, locale and status.
- Support active, suspended and closed states.
- Prevent suspended organizations from normal tenant operations while preserving controlled platform support and data export paths.
- Do not allow a normal tenant administrator to access platform-level customer records.

### 7.2 Identity and membership

- A user identity is distinct from an organization employee record.
- A user may have memberships in multiple organizations.
- Membership status must support invited, active, suspended and revoked states.
- Authentication must support login, logout/revocation, refresh rotation, password reset and email verification.
- Organization authorization is evaluated against the active membership and permissions for the requested organization.
- Never accept a client-supplied tenant ID as proof of authorization.

### 7.3 Employee management

- Create, read, update, deactivate and list employee records.
- Associate employee records with an organization and, where appropriate, a user identity.
- Store employee number, name, work email, phone where required, employment status, joining date, department, designation, location and reporting manager.
- Support search, filters, sorting and cursor or page-based pagination with documented limits.
- Enforce tenant-scoped uniqueness for employee number and relevant email rules.
- Preserve important employment changes as history rather than silently overwriting facts needed for audit or reporting.
- Apply field-level permissions to sensitive employee information.

### 7.4 Organization structure

- Create and manage departments, designations and locations.
- Prevent cross-tenant references.
- Validate reporting relationships; an employee cannot report to an employee in another tenant.
- Prevent invalid self-reporting and cycles in the reporting hierarchy.

### 7.5 Leave management

- Configure leave types and organization policies.
- Apply for leave using organization-local calendar dates.
- Support approval/rejection/cancellation with actor, timestamp and reason.
- Prevent duplicate or conflicting balance deductions.
- Make balance changes transaction-safe and auditable.
- Define how weekends, holidays, half-days, carry-forward and negative balances work before implementing policy calculations. These are configurable business rules, not assumptions hidden in code.

### 7.6 Attendance

- Record check-in/check-out events with UTC timestamps and source metadata.
- Derive local attendance dates using organization policy and timezone.
- Support correction/regularization requests with approval and audit.
- Make repeated client requests idempotent where applicable.
- Do not assume geolocation, biometric or device tracking is required. Collect such data only if a validated business requirement and privacy review justify it.

### 7.7 Audit and notifications

- Record actor, tenant, action, resource type/ID, timestamp, request ID and safe change summary for sensitive operations.
- Never store secrets or unnecessary personal data in audit payloads.
- Use a transactional outbox for important asynchronous events.
- Worker processing must be retryable and idempotent.
- Notification delivery failure must not roll back a committed business transaction.

## 8. Non-functional requirements

### Security
- Strong tenant isolation.
- Secure password hashing using Argon2id.
- Short-lived access tokens and rotating, revocable refresh tokens.
- TLS in transit.
- Least-privilege database and infrastructure credentials.
- Private object storage for confidential files.
- Rate limiting and input validation.
- Audit privileged and sensitive actions.
- Secret management outside source control.

### Reliability
- Graceful shutdown.
- Bounded request timeouts.
- Database connection pool limits.
- Health and readiness checks.
- Automated backups and tested restores.
- Defined recovery objectives before commercial production.

### Performance
Initial targets are provisional and must be measured with realistic workloads:
- Common read APIs: p95 under 500 ms at pilot load, excluding external dependencies.
- Common write APIs: p95 under 800 ms at pilot load.
- Paginated list endpoints must have bounded result sizes.
- No unbounded database queries or unbounded background retries.

### Maintainability
- Modular monolith.
- Explicit module ownership and dependency direction.
- SQL migrations in version control.
- OpenAPI contract.
- Unit, integration and tenant-isolation tests.
- Architecture decisions recorded as ADRs.

### Privacy and data lifecycle
- Collect only data needed for product functionality.
- Define retention, export, correction and deletion policies.
- Separate tenant offboarding from immediate destructive deletion.
- Backups may retain deleted data until their retention window expires; disclose and design this behavior.
- Review Indian DPDP requirements and any customer-specific jurisdictional obligations before launch.

## 9. API requirements

- REST API under `/api/v1`.
- JSON request/response format.
- Consistent error envelope and stable error codes.
- Request ID returned in response headers.
- Pagination, filtering and sorting documented.
- Idempotency keys for operations where retries could cause duplicate effects.
- OpenAPI maintained alongside implementation.
- API response models must not expose database models.
- Platform-admin endpoints must be clearly separated and independently authorized.

## 10. MVP acceptance criteria

The P0 pilot backend is accepted only when:

1. An authorized platform provisioning flow can create a tenant and initial owner.
2. The owner can authenticate and manage organization membership.
3. An admin can invite, activate, update and deactivate employees.
4. Employee records can be searched and filtered with pagination.
5. Department, designation and location references are tenant-safe.
6. A user from Tenant A cannot read, update, delete or infer protected records belonging to Tenant B.
7. Sensitive changes create audit records.
8. Migrations can build a fresh database from zero.
9. Automated tests run in CI against PostgreSQL.
10. The service deploys to staging with separate credentials and database.
11. Backup and restore steps are documented and tested.
12. OpenAPI accurately describes implemented endpoints.

P1 acceptance is defined separately in `FEATURES.md`.

## 11. Out of scope for initial backend release

- Payroll calculations and statutory filing.
- Microservices.
- Kubernetes.
- Kafka or distributed event streaming.
- Real-time chat.
- Biometric attendance.
- Employee surveillance.
- Complex workflow builder.
- AI features.
- Multi-region active-active architecture.
- Native mobile UI and web UI implementation during backend foundation.

## 12. Risks and open questions

- Target customer size and industry are not validated.
- Leave and attendance rules vary by organization and jurisdiction.
- Indian payroll/statutory requirements need specialist review.
- Employee data privacy and retention obligations need legal review.
- Pricing, plan limits and billing provider are undecided.
- Data residency, contractual SLAs and support expectations need customer discovery.
- Email/SMS/WhatsApp provider selection remains open.
- Whether the first pilot needs document uploads remains open.

## 13. Product success measures

For pilot customers:
- Time from signup to first employee onboarded.
- Percentage of invited employees who activate.
- Weekly active employee and HR users.
- Leave request completion and approval time.
- Attendance correction rate.
- Support requests per organization.
- Customer retention and willingness to pay.

Do not optimize vanity metrics such as raw endpoint count or number of modules.
