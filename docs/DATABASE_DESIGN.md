# Database Design Baseline

This is a conceptual starting point, not a final schema. Final columns, constraints and indexes must be designed alongside each feature's business rules.

## 1. Naming and identifiers

- Use UUID primary keys for externally addressable records.
- Use `created_at` and `updated_at` timestamps where appropriate.
- Store timestamps as `timestamptz` (UTC instants).
- Store organization timezone as an IANA name such as `Asia/Kolkata`.
- Use explicit status columns with constrained values or lookup tables where useful.
- Avoid soft delete by default; define lifecycle and retention semantics per entity.

## 2. Initial domain groups

### Platform and identity
- `users`
- `user_credentials`
- `user_sessions`
- `refresh_tokens`
- `organizations`
- `memberships`
- `roles`
- `permissions`
- `role_permissions`
- `membership_roles` (or a simpler role assignment model if requirements justify it)

### Organization and HR
- `departments`
- `designations`
- `locations`
- `employees`
- `employee_employment_history`
- `employee_reporting_history`

### Leave
- `leave_types`
- `leave_policies`
- `leave_policy_assignments`
- `leave_balances` or balance snapshots
- `leave_balance_ledger`
- `leave_requests`
- `leave_approval_steps`
- `holidays`

### Attendance
- `attendance_events`
- `attendance_days`
- `attendance_policies`
- `shifts`
- `shift_assignments`
- `attendance_corrections`

### Platform operations
- `audit_logs`
- `outbox_events`
- `notification_deliveries`
- `device_tokens`
- `password_resets`
- `subscriptions` (later)
- `plans` and `entitlements` (later)

### Extended HR modules
- `employee_documents`
- `expense_claims`
- `review_cycles`
- `performance_goals`
- `performance_reviews`
- `salary_structures`
- `payroll_runs`
- `payslips`
- `job_postings`
- `candidates`

## 3. Important rules

### Money
Use PostgreSQL `NUMERIC` with explicit currency code. Never use `float32` or `float64` for money.

### Time
Store actual instants in UTC. For leave and attendance, store local business dates and the applicable IANA timezone/policy context where necessary. Test daylight-saving transitions for supported regions even if the first target region does not commonly use DST.

### History
Do not overwrite employment details that need historical reporting. Use effective-dated history for salary, department, designation, reporting manager and policy assignments as requirements demand.

### Relationships
Use composite foreign keys to prevent cross-organization references. For example, an employee's department must belong to the same organization.

### Uniqueness
Define tenant-scoped unique constraints, e.g. `(organization_id, employee_number)`. Decide carefully whether work email must be unique globally, per organization or only among active employees.

### Concurrency
Use transactions, unique constraints, row locks or optimistic concurrency where needed. Leave balances and approvals require concurrency-safe updates.

## 4. Migration policy

- Goose migrations committed to Git.
- Migrations are immutable after being applied in shared environments.
- Prefer additive/expand migrations before destructive changes.
- Deploy code compatible with old and new schema during rolling updates.
- Backfill large datasets in controlled batches.
- Destructive contract migrations happen only after old code paths are removed.
- Never edit production schema manually.

## 5. SQLC policy

- Handwrite SQL in query files.
- Generate typed Go code with SQLC.
- Review generated code; do not hand-edit generated files.
- Use explicit selected columns, not `SELECT *`, for stable contracts.
- Ensure tenant scope is visible in query parameters and predicates.
- Add indexes based on actual query patterns and `EXPLAIN ANALYZE`, not guesses.

## 6. Schema review checklist

- Is tenant ownership explicit?
- Are tenant-scoped unique constraints present?
- Can a foreign key point across tenants?
- Are time and timezone semantics correct?
- Is money represented exactly?
- What happens under concurrent requests?
- Is history needed?
- What is the deletion/retention policy?
- Are indexes aligned to actual list/filter patterns?
- Can the migration be deployed without downtime?
