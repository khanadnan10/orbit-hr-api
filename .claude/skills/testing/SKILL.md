---
name: testing
description: Add meaningful unit, PostgreSQL integration, HTTP and security tests.
---

# Testing Skill

- Test business outcomes, not implementation details.
- Unit-test domain rules and service behavior.
- Use real PostgreSQL for repository and migration integration tests.
- Use `net/http/httptest` for transport tests.
- Include at least two tenants in security fixtures.
- Add negative authorization tests for every tenant-owned resource.
- Test transaction rollback and concurrency where invariants require it.
- Test timezone boundaries and local calendar dates for attendance/leave.
- Test idempotency and retry behavior for commands.
- Never use production personal data.
- Ensure tests are deterministic and clean up their data.
- Do not claim a test passed unless it was actually run.
