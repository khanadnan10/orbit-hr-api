# Local Development & Verification Guide

## 1. Prerequisites

- Go `1.26+`
- [Kiri](https://kiri.dev) (local container runtime)
- `sqlc`, `goose`, `jq`, `curl`

## 2. Start Local Infrastructure (Kiri)

```bash
make kiri-up
```

This starts:
- **PostgreSQL 17**: `localhost:5432` (`postgres` / `postgres` / `orbit_hr`)
- **Mailpit (Email UI)**: http://localhost:8025 (SMTP on `localhost:1025`)
- **Adminer (Database UI)**: http://localhost:8081
- **Swagger UI (OpenAPI)**: http://localhost:8082
  - **System**: `PostgreSQL`
  - **Server**: `172.17.0.2`
  - **Username**: `postgres`
  - **Password**: `postgres`
  - **Database**: `orbit_hr`

Stop all containers when finished:

```bash
make kiri-down
```

## 3. Migrate & Bootstrap Platform Operator

```bash
make migrate-up
make migrate-status

BOOTSTRAP_EMAIL='ops@orbit.local' BOOTSTRAP_PASSWORD='OpsPassword!123' make bootstrap
```

> Note: In `zsh`, wrap passwords containing `!` in single quotes so history expansion is not triggered.

## 4. Run API & Outbox Worker

Terminal 1 (HTTP API on `:8080`):
```bash
make run-api
```

Terminal 2 (Outbox Worker -> Mailpit SMTP):
```bash
make run-worker
```

## 5. End-to-End Smoke Check

```bash
# 1. Health & readiness
curl -s http://localhost:8080/health && echo ""
curl -s http://localhost:8080/ready && echo ""

# 2. Login as platform operator
OPS_TOKEN=$(curl -s -X POST http://localhost:8080/api/v1/auth/login \
  -H "Content-Type: application/json" \
  -d '{"email":"ops@orbit.local","password":"OpsPassword!123"}' | jq -r '.tokens.access_token')

# 3. Provision an organization
curl -s -X POST http://localhost:8080/api/v1/platform/organizations \
  -H "Authorization: Bearer $OPS_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "name": "Acme India",
    "slug": "acme-india",
    "timezone": "Asia/Kolkata",
    "owner_email": "owner@acme.local",
    "owner_full_name": "Acme Owner",
    "owner_password": "OwnerPass!123"
  }' | jq .

# 4. Login as organization owner & resolve ORG_ID
OWNER_TOKEN=$(curl -s -X POST http://localhost:8080/api/v1/auth/login \
  -H "Content-Type: application/json" \
  -d '{"email":"owner@acme.local","password":"OwnerPass!123"}' | jq -r '.tokens.access_token')

ORG_ID=$(curl -s http://localhost:8080/api/v1/me \
  -H "Authorization: Bearer $OWNER_TOKEN" | jq -r '.memberships[0].organization_id')

# 5. Create employee, leave type, balance, and submit leave request
EMP_ID=$(curl -s -X POST http://localhost:8080/api/v1/employees \
  -H "Authorization: Bearer $OWNER_TOKEN" -H "X-Organization-Id: $ORG_ID" \
  -H "Content-Type: application/json" \
  -d '{"employee_number":"EMP-001","full_name":"Aarav Sharma","work_email":"aarav@acme.local","joining_date":"2026-01-15"}' | jq -r '.employee.id')

LT_ID=$(curl -s -X POST http://localhost:8080/api/v1/leave-types \
  -H "Authorization: Bearer $OWNER_TOKEN" -H "X-Organization-Id: $ORG_ID" \
  -H "Content-Type: application/json" \
  -d '{"code":"AL","name":"Annual Leave","is_paid":true,"allow_half_day":true,"max_days_per_year":"12","exclude_weekends":true,"exclude_holidays":true}' | jq -r '.leave_type.id')

curl -s -X POST http://localhost:8080/api/v1/leave-balances/grant \
  -H "Authorization: Bearer $OWNER_TOKEN" -H "X-Organization-Id: $ORG_ID" \
  -H "Content-Type: application/json" \
  -d "{\"employee_id\":\"$EMP_ID\",\"leave_type_id\":\"$LT_ID\",\"year\":2026,\"days\":\"5\",\"reason\":\"Initial grant\"}" | jq .

REQ_ID=$(curl -s -X POST http://localhost:8080/api/v1/leave-requests \
  -H "Authorization: Bearer $OWNER_TOKEN" -H "X-Organization-Id: $ORG_ID" \
  -H "Content-Type: application/json" \
  -d "{\"employee_id\":\"$EMP_ID\",\"leave_type_id\":\"$LT_ID\",\"start_date\":\"2026-03-02\",\"end_date\":\"2026-03-02\",\"reason\":\"Test email\"}" | jq -r '.leave_request.id')

curl -s -X POST "http://localhost:8080/api/v1/leave-requests/$REQ_ID/approve" \
  -H "Authorization: Bearer $OWNER_TOKEN" -H "X-Organization-Id: $ORG_ID" | jq .
```

Check:
- **Database tables**: http://localhost:8081
- **Outbox emails**: http://localhost:8025
- **FCM Push Notifications (optional)**: Set `FCM_CREDENTIALS_FILE` or `FCM_CREDENTIALS_JSON` in `.env` for the worker, and register a device token via `POST /api/v1/devices`. Without credentials, the worker safely skips push delivery while continuing to send emails.

## 6. Automated & Load Tests

```bash
make test-pg
# Optional k6 load test:
k6 run tests/load/smoke.js
# Local Prometheus metrics:
curl -s http://localhost:8080/metrics
```

## 7. Reset / Drop Local Database

```bash
make db-reset
make migrate-up
BOOTSTRAP_EMAIL='ops@orbit.local' BOOTSTRAP_PASSWORD='OpsPassword!123' make bootstrap
```
