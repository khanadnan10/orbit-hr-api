# Operational Runbook

## 1. Staging / Production Deployment

1. Verify CI passed (`gofmt`, `go vet`, unit + PostgreSQL integration tests, `go build`).
2. Ensure environment variables are set (never reuse staging keys in production):
   - `APP_ENV=staging` (or `production`)
   - `DATABASE_URL` (Neon TLS connection string with `sslmode=require`)
   - `ACCESS_TOKEN_SIGNING_KEY` (>= 32 chars)
   - `REFRESH_TOKEN_PEPPER` (>= 32 chars)
   - `CORS_ALLOWED_ORIGINS`
3. Run database migrations before rolling out new API/worker containers:
   ```bash
   ./migrate up
   ```
4. Deploy API and worker containers (`deployments/docker/docker-compose.prod.yml`) and verify `GET /ready` returns `200`.

## 2. Backup and Restore Drill

1. Neon branches are **not** backups. Schedule daily `pg_dump --format=custom` backups to encrypted private storage (e.g., private R2 bucket).
2. Monthly restore drill into an isolated staging database:
   ```bash
   pg_restore --clean --if-exists --no-owner --dbname="$STAGING_RESTORE_URL" backup.dump
   go run ./cmd/migrate status
   ```
3. Verify row counts and run smoke queries before signing off.

## 3. Credential Rotation

1. **Signing key / refresh pepper**: rotate on a quarterly schedule or immediately if compromised. Rotating `REFRESH_TOKEN_PEPPER` invalidates existing refresh tokens and forces re-login.
2. **Database credentials**: create a new least-privilege Neon role, roll API/worker env vars, then revoke the old role.

## 4. Incident Response

1. **Triage**: check `/ready`, Caddy/API/worker structured logs by `request_id`, and Neon connection metrics.
2. **Containment**: suspend affected tenant via `PATCH /api/v1/platform/organizations/{organizationID}/status` if tenant-scoped abuse is detected; rotate exposed keys immediately.
3. **Recovery & Review**: preserve audit logs (`audit_logs`), remediate root cause, and document post-incident actions.
