# ADR 002: Shared Database and Shared Schema

- Status: Accepted for initial release
- Date: 2026-12-07

## Context
The product needs commercial multi-tenancy without the cost and complexity of provisioning a database per small customer.

## Decision
Use one PostgreSQL database and shared schema initially. Tenant-owned rows carry organization/tenant ownership. Enforce ownership in service and repository layers, database constraints, and automated isolation tests. Evaluate RLS as additional defense in depth.

## Consequences
- Lower cost and simpler migrations.
- Strong engineering discipline is mandatory.
- Dedicated database/deployment can be considered for enterprise customers later.
