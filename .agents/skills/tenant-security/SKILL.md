---
name: tenant-security
description: Review and implement tenant isolation and authorization for HRMS resources.
---

# Tenant Security Skill

This skill is mandatory whenever a change touches a tenant-owned resource, query, endpoint, worker or file.

## Required sequence
1. Identify the tenant-owned entities and the authorized actor.
2. Resolve organization context from authenticated membership.
3. Check membership state and permission.
4. Pass tenant context explicitly into service and repository methods.
5. Scope every query by tenant key.
6. Enforce same-tenant references with database constraints where possible.
7. Add negative tests using at least two tenants.

## Required tests
- Read another tenant's object by guessed ID.
- Update/delete another tenant's object.
- List/search/count/export across tenants.
- Attach a foreign-tenant relationship.
- Access after membership revocation or tenant suspension.
- Background job processing with mismatched tenant metadata.
- File signed URL request for another tenant's object.

## RLS caution
If PostgreSQL RLS is used, establish tenant context transaction-locally on the same connection/transaction as the query. Test pooled connection reuse. Do not use a superuser/BYPASSRLS application role. RLS is defense in depth, not a replacement for application authorization.

Do not approve a feature if tenant context is optional or silently inferred from untrusted input.
