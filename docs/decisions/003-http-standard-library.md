# ADR 003: Go Standard Library HTTP

- Status: Accepted
- Date: 2026-12-07

## Context
The API needs routing and middleware but has no current requirement that justifies an additional router dependency.

## Decision
Use Go 1.22+ `net/http` and `http.ServeMux`, with explicit middleware composition.

## Consequences
- No router dependency.
- Standard handlers and testing tools.
- Route grouping and middleware composition are implemented explicitly and kept small.
- Revisit only if concrete routing needs outweigh the dependency and learning cost.
