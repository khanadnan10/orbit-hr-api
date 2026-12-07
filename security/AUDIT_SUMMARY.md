# Security Audit Summary

Date: 2026-12-08
Scope: `orbit-hr-api` (Go backend-only modular monolith; no frontend or live staging URL deployed yet)

## Results

| # | Category | Status | Notes |
| --- | --- | --- | --- |
| 1 | SECRETS_EXPOSURE | PASS | `.env` in `.gitignore`, `git ls-files .env` empty, `.env.example` has placeholders only, `staging`/`production` require 32+ char keys in `config.go`. |
| 2 | DATABASE_ACCESS | PASS (LOCAL) | Composite FKs enforce tenant boundaries; `audit_logs` and `leave_balance_ledger` have append-only triggers (`00008`); non-negative `CHECK` on `leave_balances`. Use a least-privilege non-superuser role in staging/prod. |
| 3 | AUTH_MIDDLEWARE | PASS | `middleware.Authenticate` runs before all protected handlers; `RequirePlatformOperator` and `RequireTenant` return `401`/`403` appropriately. |
| 4 | ACCESS_CONTROL | PASS | All tenant queries scope by `tc.OrganizationID`; `RoleEmployee` self-scoping enforced in `leave` and `attendance` via `GetEmployeeByUserID` (`403` on IDOR). |
| 5 | FRONTEND_SECRETS | N/A | Backend-only repository. |
| 6 | SSRF | N/A | No user-supplied URL fetching in codebase. |
| 7 | CSRF | N/A | Stateless `Authorization: Bearer` JWT + JSON refresh token; no auth cookies; no state-changing `GET` routes. |
| 8 | SECURITY_HEADERS | PASS (FIXED) | Added `Content-Security-Policy: default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'` to `SecurityHeaders` (`internal/middleware/middleware.go`) and `deployments/caddy/Caddyfile` alongside `nosniff`, `DENY`, `no-referrer`, and `HSTS` (Caddy). |
| 9 | CORS | PASS | Strict `CORS_ALLOWED_ORIGINS` allowlist; never `*`; never reflects unknown `Origin`; never pairs `*` with credentials. |
| 10 | RATE_LIMITING | PASS | Per-IP token-bucket `RateLimiter` on `/api/v1/auth/login`, `/refresh`, `/invitations/accept` using `r.RemoteAddr` (ignores `X-Forwarded-For`). |
| 11 | SQL_INJECTION | PASS | All queries parameterized via SQLC + `pgx/v5`; zero string-concatenated SQL. |
| 12 | XSS | PASS | JSON-only API; `SanitizeCSVCell` prevents CSV formula injection on `/api/v1/employees/export`. |
| 13 | PAYMENT_WEBHOOKS | N/A | No Stripe/payment webhooks implemented. |
| 14 | FILE_UPLOADS | N/A | P2 document uploads not yet implemented. |
| 15 | ERROR_HANDLING | PASS | `Recover` middleware catches panics (`INTERNAL_ERROR`); no stack traces or SQL errors returned; Swagger UI is local-dev only (`Makefile`), not in prod Compose/Caddy. |
| 16 | PASSWORD_HASHING | PASS | Argon2id (`m=65536, t=3, p=2`, 16-byte random salt, constant-time compare); zero MD5/SHA1/SHA256 password hashes. |
| 17 | DEPENDENCIES | PASS | `go.mod` and `go.sum` committed with pinned versions. |

## Remaining manual verification (once staging/prod is deployed)

- Verify live `curl -sI` headers (`HSTS`, `CSP`, `nosniff`, `DENY`) and `404`/`403` on `/.env`, `/.git/config` through Caddy/Cloudflare.
- Verify staging/prod uses a non-superuser PostgreSQL role and run `govulncheck ./...` in CI.
