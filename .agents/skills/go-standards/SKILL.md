---
name: go-standards
description: Apply idiomatic, maintainable Go conventions to this repository.
---

# Go Standards Skill

- Use explicit constructors and dependencies.
- Pass `context.Context` as the first parameter for request-scoped operations.
- Do not store request contexts in long-lived structs.
- Wrap errors with operation context; preserve sentinel/type errors where needed.
- Use `errors.Is` / `errors.As` when classifying errors.
- Keep interfaces small and define them near their consumers.
- Avoid interfaces that merely mirror one concrete implementation without a testing or boundary need.
- Prefer composition over inheritance-like patterns.
- Keep package APIs small.
- Avoid global mutable state.
- Use `log/slog` or the repository's chosen structured logger.
- Use `http.Handler` and `http.HandlerFunc` for transport.
- Handle graceful shutdown and server timeouts.
- Add tests for edge cases and error paths.
- Do not introduce frameworks or dependencies without an ADR.
