# Security Architecture and Baseline Controls

## 1. Data classification

Treat the following as sensitive:
- Authentication credentials and tokens.
- Employee contact and identity data.
- Employment details and reporting relationships.
- Attendance and location-related records.
- Leave and health-related absence details.
- Salary, payroll and bank information.
- Uploaded employee and company documents.

Do not collect sensitive fields simply because they may be useful later.

## 2. Authentication

- Hash passwords with Argon2id using reviewed parameters and per-password salts.
- Never store plaintext passwords.
- Use short-lived access tokens.
- Use opaque refresh tokens stored hashed server-side; rotate on refresh and detect reuse.
- Revoke sessions on logout, password reset, account suspension and relevant security events.
- Verify email for account activation where required.
- Use generic login/reset responses where needed to reduce account enumeration.
- Apply rate limits to login, reset and invitation endpoints.

If JWT access tokens are used, validate algorithm, issuer, audience, expiry and key ID. Do not accept arbitrary algorithms or trust token claims without signature verification.

## 3. Authorization

- Deny by default.
- Check permission for every protected action.
- Separate platform-level permissions from organization permissions.
- Enforce object-level authorization and tenant ownership.
- Do not rely on frontend-hidden buttons.
- Do not let a role name alone bypass tenant scoping.
- Keep role and permission changes auditable.

## 4. HTTP protections

- TLS in production.
- Request body size limits.
- Read, write, header and idle timeouts.
- Strict input validation.
- Safe CORS allowlist for browser clients.
- CSRF protection if cookie-based authentication is used.
- Security headers where applicable.
- Rate limiting at edge and/or application layer.
- Safe error responses; no SQL errors or stack traces to clients.
- Validate forwarded headers only from trusted proxies.

## 5. Secrets and keys

- No secrets in Git, Docker images, logs or test fixtures.
- Separate credentials by environment.
- Rotate credentials when exposed and on a defined schedule.
- Use a managed secret store or protected deployment environment variables.
- Define key rotation and recovery for signing/encryption keys.
- Never reuse staging keys in production.

## 6. Database

- Least-privilege application role.
- TLS database connections.
- Tenant-scoped queries and constraints.
- Parameterized SQL through SQLC/pgx.
- No production access from developer laptops by default.
- Backups encrypted and access-controlled.
- Test restore procedures.
- Review connection pool and RLS behavior if RLS is enabled.

## 7. Files

- Private R2 bucket.
- Random/server-generated object keys.
- Short-lived signed URLs.
- Authorization before issuing URLs.
- Enforce upload size and type limits.
- Do not trust file extensions or client MIME type.
- Malware scanning/quarantine before files are downloadable.
- Avoid public buckets for employee documents.
- Record file ownership, tenant, uploader and lifecycle in PostgreSQL.

## 8. Audit

Audit at minimum:
- Login/session security events.
- Membership and role changes.
- Employee create/update/deactivation.
- Changes to sensitive employment fields.
- Leave approval/rejection and balance adjustments.
- Attendance regularization.
- Platform support access and tenant suspension.

Audit records should be append-only at the application level, access-controlled and retained according to policy. Avoid logging full before/after values for highly sensitive fields; use safe diffs and redaction.

## 9. Privacy and compliance

This document is an engineering baseline, not a legal compliance certification. Before launch:
- Review applicable Indian DPDP requirements and rules.
- Review labour, payroll, tax and employment record requirements relevant to product scope.
- Define controller/processor responsibilities contractually.
- Define privacy notice, data processing terms, retention, deletion and breach response.
- Review cross-border processing and data residency commitments.
- Obtain qualified legal/security review for customer contracts and regulated use cases.

## 10. Incident response

Create a runbook covering:
- Detection and severity classification.
- Containment and credential rotation.
- Evidence preservation.
- Customer and regulator notification assessment.
- Recovery and validation.
- Post-incident review and corrective actions.

## 11. Release blockers

Do not launch a customer pilot with real employee data if:
- Cross-tenant isolation tests fail.
- Secrets are exposed.
- Backups cannot be restored.
- Admin actions are unaudited.
- Production TLS/access controls are missing.
- Employee documents are publicly accessible.
- Critical vulnerabilities remain unresolved.
