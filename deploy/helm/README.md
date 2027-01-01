# Helm

Chart: `agent-governance/`.

It installs the API, the enrolment gateway, the console, PostgreSQL, Redis, and NATS. With `otel.enabled` (the default) it also installs an OpenTelemetry Collector, Tempo, Prometheus, Loki, and Grafana. Grafana signs in as `admin` with `otel.grafana.adminPassword`. Policy and audit run inside the API process. Set `workers.policy.enabled` and `workers.audit.enabled` when those become separate binaries; the chart then schedules a health slot under that service name.

`postgres.password`, `postgres.appPassword`, `redis.password`, and (while `otel.enabled` is true) `otel.grafana.adminPassword` have no defaults. `helm template` and `helm install` fail until they are set, unless `postgres.existingSecret` names a Secret that already holds `admin-dsn`, `app-dsn`, `postgres-password`, `app-password`, `redis-password`, and (while `otel.enabled` is true) `grafana-password`. Do not commit those values.

`postgres.external.enabled` and `redis.external.enabled` skip the in-cluster database and cache and point the pods at `host` and `port`. External Postgres uses `sslmode=require`. The laptop path leaves both disabled and keeps `sslmode=disable`. NATS stays in the cluster. The NATS pod runs JetStream with a file store. A Job creates the `AGENT_EVENTS` stream, the `control-plane` consumer (`max_deliver` 5), and the `AGENT_EVENTS_DLQ` stream on `agent-governance.dlq.>`. The API pod receives `GOVERNANCE_NATS_URL` and does not connect until `GOVERNANCE_MESSAGING_BACKEND` is set.

The laptop install is `deploy/install.sh`. This chart is the cluster path. It does not mint an enrolment token; `templates/NOTES.txt` has the port-forward steps.
