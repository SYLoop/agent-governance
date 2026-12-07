# Helm

Chart: `agent-governance/`.

It installs the API, the enrolment gateway, the console, PostgreSQL, Redis, and NATS. With `otel.enabled` (the default) it also installs an OpenTelemetry Collector, Tempo, Prometheus, Loki, and Grafana. Grafana signs in anonymously as Admin. No Grafana password is set. Policy and audit run inside the API process. Set `workers.policy.enabled` and `workers.audit.enabled` when those become separate binaries; the chart then schedules a health slot under that service name.

`postgres.password`, `postgres.appPassword`, and `redis.password` have no defaults. `helm template` and `helm install` fail until they are set. Do not commit those values.

The laptop install is `deploy/install.sh`. This chart is the cluster path. It does not mint an enrolment token; `templates/NOTES.txt` has the port-forward steps.
