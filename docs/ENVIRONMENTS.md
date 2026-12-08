# Environments and Configuration

## 1. Environments

### Local
- Go API and worker.
- Docker Compose.
- Local PostgreSQL for fast development/integration tests.
- Mailpit for email capture.
- Optional local S3-compatible storage only when file functionality is implemented.

Neon development branches may also be used for realistic integration work, but local PostgreSQL should remain available for reproducible tests.

### Staging
- Separate deployment and credentials.
- Separate Neon database/branch with synthetic data.
- Test email provider/sandbox.
- Test payment configuration when billing exists.
- No production employee data.
- Production-like migrations and deployment process.

### Production
- Separate Neon production database and credentials.
- Separate R2 bucket or strict environment separation.
- TLS and restricted ingress.
- Automated backups and restore drills.
- Monitoring and alerts.
- Access limited to authorized operators.

## 2. Configuration

Use environment variables or a secret manager. Validate required values at startup and fail fast on invalid configuration.

Example variable names (values must not be committed):
- `APP_ENV`
- `HTTP_ADDR`
- `DATABASE_URL`
- `DATABASE_MAX_CONNS`
- `DATABASE_MIN_CONNS`
- `ACCESS_TOKEN_SIGNING_KEY`
- `ACCESS_TOKEN_ISSUER`
- `ACCESS_TOKEN_AUDIENCE`
- `REFRESH_TOKEN_PEPPER`
- `CORS_ALLOWED_ORIGINS`
- `LOG_LEVEL`
- `R2_ACCOUNT_ID`
- `R2_ACCESS_KEY_ID`
- `R2_SECRET_ACCESS_KEY`
- `R2_BUCKET`
- `PUBLIC_APP_URL`
- `FCM_CREDENTIALS_FILE` (optional path to Firebase service account JSON for FCM HTTP v1 push)
- `FCM_CREDENTIALS_JSON` (optional inline Firebase service account JSON for FCM HTTP v1 push)

Do not put actual credentials in `.env.example`.

## 3. Neon guidance

- Use separate development, staging and production database environments.
- Understand branch lifecycle, compute suspension, restore and retention limits.
- A branch is not a backup.
- Use provider-recommended connection strings/pooling mode.
- Configure pool limits to fit Neon compute and connection constraints.
- Test migrations against a fresh database and a production-like copy.
- Review current plan limits and service terms before production commitments.

## 4. Cloudflare guidance

- Use DNS and security features appropriate to the service.
- Cloudflare Pages can host static web frontends later.
- Cloudflare R2 is for private object storage, not a public employee-document bucket.
- Do not move the main Go API to Workers merely because Cloudflare is already used.
- Keep secrets environment-specific.
- Review current vendor limits, pricing, data processing terms and regional behavior before launch.

## 5. Local Compose policy

Keep Compose minimal. Add dependencies only when the feature requires them. Do not run production-like infrastructure locally merely for appearance.
