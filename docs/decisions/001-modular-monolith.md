# ADR 001: Modular Monolith

- Status: Accepted
- Date: 2026-12-07

## Context
The product is being built by one developer. Microservices would add deployment, networking, observability and data-consistency costs before there is a scale or team requirement.

## Decision
Use one Go codebase with explicit business modules. Deploy API and worker as separate processes from the same codebase where useful.

## Consequences
Positive:
- Lower operational complexity.
- Easier transactions across modules.
- Faster iteration for a solo developer.

Trade-offs:
- Module boundaries must be enforced through code review and tests.
- Independent scaling is limited until a module is extracted.

Revisit when measurable scaling, team ownership or availability needs justify extraction.
