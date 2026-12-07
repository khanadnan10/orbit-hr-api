.PHONY: fmt vet test build sqlc migrate-up migrate-status up down

fmt:
	gofmt -w .

vet:
	go vet ./...

test:
	go test -race ./...

build:
	go build ./...

sqlc:
	sqlc generate

migrate-up:
	go run ./cmd/migrate up

migrate-status:
	go run ./cmd/migrate status

up:
	docker compose up -d

down:
	docker compose down
