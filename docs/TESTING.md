# Testing Strategy

## 1. Test layers

### Unit tests
Test pure domain rules and application services with controlled dependencies:
- permission decisions
- employee validation
- leave-day calculations
- balance rules
- attendance date derivation
- idempotency behavior

### Repository/integration tests
Run against real PostgreSQL:
- SQL query correctness
- constraints and foreign keys
- transaction rollback
- concurrency behavior
- migrations from empty schema
- tenant-scoped queries

Do not substitute SQLite for PostgreSQL integration tests.

### HTTP tests
Use `net/http/httptest`:
- status codes and error envelope
- request validation
- authentication middleware
- authorization
- request ID propagation
- body size and timeout behavior

### Security tests
- cross-tenant read/write attempts
- IDOR attempts using guessed IDs
- privilege escalation
- revoked membership
- suspended tenant
- refresh-token replay
- rate-limit behavior
- sensitive log redaction

### End-to-end tests
Exercise complete workflows:
- provision organization and owner
- invite employee
- activate account
- update employee
- submit and approve leave
- check in/out and regularize attendance

## 2. Test data

Use deterministic synthetic fixtures with at least two organizations and users with different roles. Never use production personal data in test fixtures.

## 3. Concurrency tests

Test concurrent:
- leave submissions against the same balance
- approval actions
- refresh-token rotation
- attendance check-in requests with same idempotency key
- employee number creation collisions

Use database constraints and transactions as the final authority.

## 4. CI gates

At minimum:
- `gofmt` check
- `go vet`
- unit tests
- integration tests against PostgreSQL
- build
- migration validation
- dependency vulnerability scan
- container scan when image build is introduced

Add linting once the tool configuration is agreed. Pin tool versions in CI.

## 5. Test quality

A test must assert the business outcome and authorization boundary, not just that an endpoint returned 200. Include negative tests for every protected resource.
