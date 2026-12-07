# ADR 004: Managed Data and Edge Services

- Status: Accepted as initial provider direction; production plan subject to validation
- Date: 2026-12-07

## Context
Neon and Cloudflare are already available to the project. Managed PostgreSQL and object/edge services reduce the operational burden of a solo developer.

## Decision
Use Neon PostgreSQL as the primary database. Use Cloudflare DNS and appropriate edge security features. Use Cloudflare R2 for private object storage when document functionality is implemented. Keep the Go API on a VPS initially.

## Consequences
- Less database and object-storage operations to manage.
- Provider limits, pricing, region, connection behavior, retention and contractual terms must be checked before production.
- Keep SQL and S3-compatible storage access behind interfaces where practical, without building premature provider abstractions.
- A Neon branch is not a backup.
