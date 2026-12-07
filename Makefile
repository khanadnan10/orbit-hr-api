KIRI_DOCKER := DOCKER_CONFIG=/tmp DOCKER_HOST=unix://$(HOME)/.kiri/run/docker.sock /Applications/Kiri.app/Contents/Resources/bin/docker
DATABASE_URL ?= postgres://postgres:postgres@localhost:5432/orbit_hr?sslmode=disable

.PHONY: fmt vet test test-pg build sqlc migrate-up migrate-status kiri-up kiri-down db-reset bootstrap run-api run-worker

fmt:
	gofmt -w .

vet:
	go vet ./...

test:
	go test -p 1 -race ./...

test-pg:
	DATABASE_URL="$(DATABASE_URL)" go test -p 1 -race -v ./...

build:
	go build ./...

sqlc:
	sqlc generate

migrate-up:
	DATABASE_URL="$(DATABASE_URL)" go run ./cmd/migrate up

migrate-status:
	DATABASE_URL="$(DATABASE_URL)" go run ./cmd/migrate status

kiri-up:
	@$(KIRI_DOCKER) start orbit-hr-postgres >/dev/null 2>&1 || \
		$(KIRI_DOCKER) run -d --name orbit-hr-postgres -e POSTGRES_USER=postgres -e POSTGRES_PASSWORD=postgres -e POSTGRES_DB=orbit_hr -p 5432:5432 postgres:17-alpine
	@$(KIRI_DOCKER) start orbit-hr-mailpit >/dev/null 2>&1 || \
		$(KIRI_DOCKER) run -d --name orbit-hr-mailpit -p 1025:1025 -p 8025:8025 axllent/mailpit:v1.24
	@$(KIRI_DOCKER) start orbit-hr-adminer >/dev/null 2>&1 || \
		$(KIRI_DOCKER) run -d --name orbit-hr-adminer -p 8081:8080 adminer:latest
	@$(KIRI_DOCKER) start orbit-hr-swagger >/dev/null 2>&1 || \
		$(KIRI_DOCKER) run -d --name orbit-hr-swagger -p 8082:8080 -e SWAGGER_JSON=/spec/openapi.yaml -v "$(CURDIR)/api/openapi:/spec:ro" swaggerapi/swagger-ui

kiri-down:
	@$(KIRI_DOCKER) stop orbit-hr-postgres orbit-hr-mailpit orbit-hr-adminer orbit-hr-swagger >/dev/null 2>&1 || true

db-reset:
	@$(KIRI_DOCKER) exec orbit-hr-postgres psql -U postgres -c "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = 'orbit_hr' AND pid <> pg_backend_pid();" >/dev/null
	@$(KIRI_DOCKER) exec orbit-hr-postgres psql -U postgres -c "DROP DATABASE IF EXISTS orbit_hr;"
	@$(KIRI_DOCKER) exec orbit-hr-postgres psql -U postgres -c "CREATE DATABASE orbit_hr;"

bootstrap:
	DATABASE_URL="$(DATABASE_URL)" go run ./cmd/bootstrap

run-api:
	DATABASE_URL="$(DATABASE_URL)" CORS_ALLOWED_ORIGINS="$${CORS_ALLOWED_ORIGINS:-http://localhost:3000,http://localhost:8082}" go run ./cmd/api

run-worker:
	DATABASE_URL="$(DATABASE_URL)" SMTP_HOST="$${SMTP_HOST:-localhost}" SMTP_PORT="$${SMTP_PORT:-1025}" SMTP_FALLBACK_TO="$${SMTP_FALLBACK_TO:-dev@orbit-hr.local}" go run ./cmd/worker
