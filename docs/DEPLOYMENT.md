# Deployment and Release Strategy

## 1. Initial topology

- One VPS initially hosts the Go API, worker and Caddy reverse proxy.
- Neon hosts PostgreSQL.
- Cloudflare manages DNS and applicable edge protections.
- Cloudflare R2 stores private files when enabled.
- GitHub Actions runs CI and builds container images.

A single VPS is acceptable for an early controlled pilot only if backups, access controls, monitoring and recovery are in place. It is not automatically a high-availability production architecture.

## 2. Branch strategy

Suggested:
- `main`: production-ready.
- `develop`: staging integration.
- `feature/<name>`: task branches.

Use pull requests and required CI checks. Keep the workflow simple enough for a solo developer.

## 3. Image promotion

Build an immutable image tagged with the commit SHA. Deploy that exact image to staging, validate it, then promote the same image to production. Do not rebuild different artifacts for each environment.

## 4. Database migrations

- Back up before high-risk migrations.
- Run migrations as a controlled deployment step.
- Prefer expand/contract migrations.
- Ensure old and new application versions can tolerate the transition where deployment overlap exists.
- Never assume a down migration is safe for data-bearing production tables.
- Have a forward-fix plan.

## 5. Rollback

Application rollback is only safe if the current database schema remains compatible with the previous application version. If not, use a forward fix or restore procedure. Document the decision for each destructive migration.

## 6. Production checklist

- TLS configured.
- Firewall and SSH access restricted.
- Non-root container user where practical.
- Secrets stored outside Git and image layers.
- Database access restricted.
- Backups enabled and restore tested.
- Logs and metrics available.
- Alerts for API failures, worker backlog, database connectivity and disk pressure.
- Rate limiting enabled.
- Health and readiness checks configured.
- Incident contact and runbooks available.
