# BUILD-REPORT

Package: observability
Component: WP3 — OpenTelemetry traces, metrics, and logs
Date: 2026-12-07
Commit: `d76af0c` on `wp3-otel` (module `84921f5`, instrumentation `e040bb0`, deploy `d76af0c`). This report is the following commit.

## What was built

`observability` is the process-wide OpenTelemetry installer. `Install` sets a W3C trace-context propagator and a real SDK so span ids exist even when no collector is configured. `OTEL_EXPORTER_OTLP_ENDPOINT` turns on OTLP gRPC for traces, metrics, and logs. Without it, spans are batched and discarded in-process. `OTEL_SDK_DISABLED=true`, `1`, or `yes` leaves the noop providers. `OTEL_SERVICE_NAME` overrides the service argument.

HTTP instrumentation is local, not `otelhttp`. A server span records method, path, and status. It does not record headers, the query string, or the body. The client transport injects `traceparent` and `tracestate` only.

Redaction runs before export. Attribute keys whose last segment is a prompt, tool payload, command, or secret name are dropped. Other strings pass through `contracts/redact`. The same filter wraps span events and the slog handler, and a log processor scrubs records again before the batch exporter. Metric label values are a fixed set (`allow`, `deny`, `hold`, `warn`, `error`, `ack`, `engage`, `release`, or `other`).

Call sites:

| Process | What is recorded |
|---|---|
| API (`services/api`) | HTTP span `api METHOD path`. Kill engage, release, and ack events. Engage stamps `traceparent` on the command and keeps it in memory so the control view can attach it. Ack of a first delivery records propagation seconds. |
| Policy | Spans `policy.evaluate`, `policy.evaluate.mcp`, `policy.evaluate.models`, and `governance.policy.decision.latency`. The path, command, model id, server name, and URL are not attributes. |
| Spend | Spans `spend.decide` and `spend.ingest`. Counters `governance.spend.decisions` and `governance.spend.usd`. The handler is wrapped as component `spend`. |
| Enforcement | Span `enforcement.decide` and counter `governance.enforcement.decisions`. The result is allow, deny, or hold. The command text is not an attribute. |
| Endpoint agent | Client transport component `endpoint`. `endpoint.kill.apply` continues the command's `traceparent`. |
| Console | HTTP span component `console`. The spend and control clients inject `traceparent`. |

The gateway is not instrumented. Policy and spend run inside the API process in Compose and Helm, so those spans are on the API service.

Deploy, one config shared by Compose and Helm under `deploy/helm/agent-governance/files/otel/`:

- Collector `otel/opentelemetry-collector-contrib:0.166.0`. OTLP gRPC 4317, OTLP HTTP 4318, Prometheus exporter 8889, health 13133. Traces to Tempo, metrics to the Prometheus exporter, logs to Loki's OTLP endpoint.
- Tempo `grafana/tempo:2.10.10`, local storage, 24h block retention.
- Loki `grafana/loki:3.6.23`, filesystem, auth off, structured metadata on.
- Prometheus `prom/prometheus:v3.16.0` scrapes the collector's 8889.
- Grafana `grafana/grafana:13.2.7`. Sign-in as `admin` with an operator-supplied password (anonymous Admin until 2027-01-01). The chart and the compose file hold no default for it. Dashboard `ag-governance` has policy decision latency, enforcement rate by result, spend over the last hour, kill-switch propagation, and kill-switch events.

The API and the console set `OTEL_EXPORTER_OTLP_ENDPOINT=http://<collector>:4317`. `otel.enabled` defaults to true. `api.replicas` and `gateway.replicas` stay 1.

Prometheus names were read from collector 0.166.0 after one export, and the dashboard uses those names: `governance_policy_decision_latency_seconds`, `governance_enforcement_decisions_total`, `governance_spend_usd_total`, `governance_killswitch_propagation_seconds`, `governance_killswitch_events_total`.

## Commands

Working directory `/agent/repos/agent-governance`. `go version go1.27.4 linux/amd64`. golangci-lint `2.15.0`. Helm `v3.16.4`. Collector, Tempo, Loki, and Prometheus binaries were the release archives for the image tags above.

```sh
make fmt-check
make lint
make test
helm lint deploy/helm/agent-governance --set postgres.password=… --set postgres.appPassword=… --set redis.password=…
otelcol-contrib validate --config=deploy/helm/agent-governance/files/otel/collector.yaml
loki -config.file=deploy/helm/agent-governance/files/otel/loki.yaml -verify-config
tempo -config.file=deploy/helm/agent-governance/files/otel/tempo.yaml -config.verify=true
bash acceptance/perf/smoke.sh
OTEL_SDK_DISABLED=true bash acceptance/perf/smoke.sh
```

The collector was then started with the committed config. Tempo and Loki were the committed configs with data directories under `/tmp/otelstack`, and Tempo's OTLP port moved to 14317 so it could share a host with the collector. A throwaway program called `Install`, `Start("policy.evaluate")`, `Info`, and the six recorders against `http://127.0.0.1:4317`.

## Test results

`make fmt-check`, `make lint` (0 issues in every module), and `make test` exited 0 on this tree. Detail and the exported series are in `TEST-REPORT.md`.

`helm lint` printed `1 chart(s) linted, 0 chart(s) failed` and recommended an icon. `helm template` with `otel.enabled=false` contained no `OTEL_` lines. With the default, the API env is `OTEL_SERVICE_NAME=api` and `http://agent-governance-otel:4317`.

Collector `validate` exited 0. Loki printed `config is valid`. Tempo `-config.verify=true` exited 0 with no output. Prometheus 3.16.0 printed `Completed loading of configuration file` for the committed `prometheus.yaml`.

After the sample export, the collector's own metrics were:

```text
otelcol_exporter_sent_spans{exporter="otlp_grpc/tempo",server_address="127.0.0.1",server_port="14317"} 1
otelcol_exporter_sent_log_records{exporter="otlp_http/loki",server_address="127.0.0.1",server_port="3100",url_path="/otlp/v1/logs"} 1
otelcol_exporter_sent_metric_points{exporter="prometheus"} 24
```

Tempo search returned trace `2cf14b57ba11b70db775960a82ffc830`, root service `api`, root span `policy.evaluate`. The trace JSON is 429 bytes and does not contain `PROMPT`. Loki `query_range` for `{service_name="api"}` returned one line, `kill engaged`.

## Evidence

- `observability/redact_test.go` (`TestSpanDropsSecretsPromptsAndToolPayloads`, `TestLogDropsSecretsAndPayloads`), `observability/http_test.go`, `observability/metrics_test.go`, `services/api/otel_test.go`, `services/policy/otel_test.go`, `services/spend/otel_test.go`, `endpoint/agent/enforce/otel_test.go`, `console/otel_e2e_test.go`
- Dashboard: `deploy/helm/agent-governance/files/otel/grafana/dashboards/governance.json`
- Smoke JSON from this machine is quoted in `TEST-REPORT.md`. `acceptance/perf/out/` is gitignored.

## Honest negatives

- Datadog was not run. There is no API key, and this product is self-hosted. Redaction happens before export, so a Datadog exporter would receive the same spans and logs this collector received. The comparison is that path, not a second vendor project. Trace context is W3C `traceparent` only. Baggage is not copied.
- Grafana 13.2.7 was not started. The dashboard JSON parses, and `helm template` embeds it. Datasource provisioning was not executed, so this run did not open the panels.
- The local Tempo process listened on 14317. The committed file listens on 4317, which is correct when Tempo and the collector are different containers. Compose and Helm were not started as a stack. Docker on this machine came up after `docker.io` was installed, and it was used for the perf smoke, not for `docker compose up`.
- `traceparent` is process memory plus the command JSON. It is not a database column. An API restart drops the link between engage and a later poll.
- Compose does not run `endpoint/agent/cmd/agent`. The third hop exists in `console/otel_e2e_test.go`, which uses the real console server, the real endpoint runtime, and a test HTTP plane that calls the same `Wrap` and `TraceParent` helpers. `Server.stampKill` is covered by `services/api/otel_test.go`. That test does not open Postgres.
- Harness OTel export (consuming Claude Code or another agent's telemetry) was not built. GenAI semantic conventions are not adopted beyond the attributes named above.
- The gateway, the enrolment path, and the audit store are not OTel spans.
- CI for this branch is not in this file. It is recorded on the pull request after the push.

## Out of scope

Backstage, Cilium NetworkPolicy, Terragrunt, and a hosted Datadog account. Those are other work packages. The existing Prometheus registry on the policy push metrics is unchanged and is not the OTel pipeline.
