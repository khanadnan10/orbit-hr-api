---
name: code-review
description: Review backend changes for correctness, security, tenant isolation and maintainability.
---

# Code Review Skill

Review in this order:

1. Does the change meet a documented requirement?
2. Can it leak or mutate another tenant's data?
3. Are authentication and object-level permissions enforced?
4. Are business invariants protected under concurrency?
5. Are transactions and idempotency correct?
6. Are errors handled and mapped safely?
7. Are sensitive values absent from logs and responses?
8. Are schema constraints and indexes appropriate?
9. Are migrations deployable and compatible?
10. Are tests meaningful, including negative cases?
11. Is OpenAPI updated?
12. Is complexity justified for a solo-maintained modular monolith?

Report findings by severity with file/line references. Do not approve based only on formatting or successful compilation.
