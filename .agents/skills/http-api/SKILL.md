---
name: http-api
description: Design and implement versioned REST endpoints with Go net/http.
---

# HTTP API Skill

- Use `net/http` and `http.ServeMux`; Go 1.22+ method/path patterns are available.
- Keep handlers thin: decode, validate transport shape, call service, map response.
- Do not place SQL or business rules in handlers.
- Set request body limits and reject unknown/malformed input where appropriate.
- Use explicit request and response DTOs; never serialize database rows directly.
- Return consistent error envelopes and stable error codes.
- Propagate request IDs.
- Apply authentication, tenant context and permission middleware in a deliberate order.
- Set server read-header, read, write and idle timeouts.
- Use `httptest` for handler tests.
- Update OpenAPI for every public contract change.
- Never reveal whether a guessed identifier belongs to another tenant.
