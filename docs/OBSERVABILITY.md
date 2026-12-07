# Observability

## Logs
Use Go structured logging (`log/slog` is sufficient initially). Include:
- timestamp
- severity
- service/environment
- request ID
- route template
- status
- duration
- actor ID where safe
- organization ID where safe and necessary

Never log access/refresh tokens, passwords, secrets, full request bodies by default, salary values or identity-document contents.

## Metrics
Start with service and database basics:
- request count, latency and error rate
- active/in-use database connections
- query latency where practical
- worker queue/outbox backlog
- retry and terminal failure counts
- process CPU/memory
- deployment version

Prometheus/Grafana can be introduced when useful; avoid operating a large observability stack before there is a need. At minimum, production must have actionable health monitoring and alerts.

## Tracing
Add distributed tracing only when debugging across multiple components becomes difficult. A modular monolith does not require tracing infrastructure on day one.

## Alerts
Prioritize:
- API unavailable
- elevated 5xx rate
- database connection failures
- worker backlog or repeated failures
- backup failure
- storage capacity or disk pressure
- certificate expiry where not fully managed

## Operational dashboards
Separate technical health from business metrics. Do not expose employee-level sensitive data in general operational dashboards.
