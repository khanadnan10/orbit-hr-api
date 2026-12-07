# Operations Runbook Baseline

## Backups and recovery
- Enable provider-supported automated backups/PITR appropriate to the production plan.
- Define target RPO and RTO before onboarding customers with critical workflows.
- Perform restore drills into an isolated environment.
- Record who can initiate restores and how customer impact is assessed.
- Do not treat Neon branches as the only backup mechanism.

## Customer lifecycle
Define procedures for:
- onboarding
- organization owner change
- tenant suspension
- data export
- contract termination
- retention and deletion
- restoring access
- support access

## Support access
- Require a ticket/reason.
- Use least privilege and time-bounded access.
- Record operator, tenant, purpose, start/end and actions.
- Do not use shared admin accounts.

## Incident handling
1. Classify severity.
2. Contain the issue.
3. Preserve relevant logs/evidence.
4. Rotate compromised credentials.
5. Assess affected tenants and data.
6. Determine notification obligations with qualified counsel.
7. Restore service safely.
8. Document root cause and prevention.

## Deployment
Use `docs/DEPLOYMENT.md`. Avoid manual production changes that are not recorded in version control or an incident/change record.
