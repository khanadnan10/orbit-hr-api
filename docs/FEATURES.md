# Feature Catalogue and Acceptance Criteria

## P0 — Organization and employee core

### Organization provisioning
- Given a valid provisioning request, create an organization and initial owner membership atomically.
- Duplicate/invalid organization identifiers return stable errors.
- Provisioning is rate-limited and protected against abuse.
- The initial owner receives a secure activation/invitation flow.

### Membership
- Admin can invite a user to an organization.
- Invitation token is single-use, time-limited and stored safely (hashed where feasible).
- Revoked or suspended membership cannot access tenant resources.
- A user may belong to more than one organization.

### Employee directory
- Admin with permission can create and update employee records.
- Employee number uniqueness is scoped to organization.
- Search and filters cannot return records from another organization.
- Employee deactivation preserves required history.
- Sensitive fields are returned only to roles with permission.

### Organization structure
- Department, designation and location belong to one organization.
- Employee references must point to resources in the same organization.
- Reporting manager must belong to the same organization and cannot be self.

## P1 — Leave

### Leave request
- Employee can submit a request within policy.
- Invalid dates and policy violations are rejected with actionable errors.
- Retried submission with the same idempotency key does not create duplicates.
- Balance reservation/deduction follows an explicit policy and transaction.

### Approval
- Only an authorized approver can approve/reject.
- Decision records actor, time and optional reason.
- Repeated approval is handled idempotently.
- Concurrent approval attempts cannot produce conflicting final states.

## P1 — Attendance

### Check-in/check-out
- Authenticated employee can record attendance for their own identity.
- Repeated request with same idempotency key is safe.
- Organization timezone and policy determine attendance date.
- Employees cannot alter another employee's attendance without explicit permission.

### Regularization
- Employee can request correction.
- Authorized manager/HR can decide.
- Original events and correction history remain auditable.

## P2 — Extended HR & Notifications

### Password reset
- User can request a single-use, time-limited password reset token (stored hashed).
- Confirming a valid token updates credentials and revokes active sessions.

### Documents
- Tenant-scoped employee document metadata with S3/R2 presigned upload and download URLs.
- Access restricted to authorized HR/owner or the owning employee.

### Expenses
- Employees can submit expense claims with `NUMERIC` monetary amounts and currency.
- Authorized approvers can approve, reject, or mark claims reimbursed with outbox notifications.

### Performance
- Organizations can manage review cycles, employee goals, and performance reviews.
- Completing a review emits an outbox notification to the employee.

### Payroll
- Tenant-scoped salary structures (`NUMERIC` earnings/deductions), payroll runs, and generated payslips.
- Finalized payroll runs lock payslips against further mutation.

### Recruitment
- Tenant-scoped job postings and candidate pipeline tracking across hiring stages.

### Push notifications (FCM)
- Authenticated users can register and unregister FCM device tokens (`POST /api/v1/devices`, `POST /api/v1/devices/unregister`), scoped by `(organization_id, user_id)`.
- Outbox worker dispatches pure-Go FCM HTTP v1 push notifications (alongside email) for leave, attendance regularization, expense, and performance review events, automatically pruning unregistered tokens.

## Common acceptance criteria

Every feature must also satisfy:
- authentication and permission checks
- tenant isolation
- validation
- documented errors
- audit requirements
- unit and integration tests
- OpenAPI update
- safe structured logging
