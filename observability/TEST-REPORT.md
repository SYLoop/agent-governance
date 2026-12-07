# TEST-REPORT

Package: observability
Component: WP3 — OpenTelemetry traces, metrics, and logs
Date: 2026-12-07
Commit: `d76af0c` on `wp3-otel`. This report is the following commit.

## Scope

Unit tests that an in-memory exporter sees spans and metrics, a redaction test, a console-to-endpoint trace test, config checks for the collector and backends, and one perf smoke with the SDK on and one with it off. This report does not cover a browser session in Grafana, a Kubernetes install, or Datadog.

## Commands

Working directory `/agent/repos/agent-governance`. `go1.27.4 linux/amd64`. golangci-lint `2.15.0`. Helm `v3.16.4`. Host `Linux-6.12.115+ x86_64`, CPU `Intel(R) Xeon(R) Processor`, `MemTotal: 16387320 kB`, 4 CPUs. Postgres for the smoke was `postgres (PostgreSQL) 16.16 (Debian 16.16-1.pgdg13+1)`.

```sh
make fmt-check
make lint
make test
cd observability && go test -count=1 -run TestOverhead -v .
bash acceptance/perf/smoke.sh
OTEL_SDK_DISABLED=true bash acceptance/perf/smoke.sh
```

`make test` is `go test ./...` in each `go.work` module. The smoke binary is `services/api/cmd/controlplane`, which calls `observability.Install`. The first smoke left `OTEL_EXPORTER_OTLP_ENDPOINT` unset, so the SDK assigned trace ids and discarded spans. The second set `OTEL_SDK_DISABLED=true`.

## Unit tests

`make test` exited 0. `make lint` reported `0 issues` in every module, including `observability`. `make fmt-check` exited 0.

What the new tests assert:

- `TestSpanDropsSecretsPromptsAndToolPayloads` and `TestLogDropsSecretsAndPayloads`: a span and a log given a prompt, a tool payload, and an `sk-` key do not contain those values. A non-secret attribute remains. The redaction placeholder is present for a string that is not a denied key.
- `TestHTTPSpanOmitsBodyHeadersAndQuery`: the HTTP server span has no body, no `Authorization` value, and no query token. `TestClientInjectsTraceParent`: the client transport's child span shares the trace id.
- `TestMetricsAreRecorded`: the six instruments record, and a decision label of `PROMPT-BODY-DO-NOT-EXPORT` is stored as `other`.
- `TestEvaluateContextRecordsLatencyWithoutPayload` and `TestEvaluateMCPContextCountsBlocks` (policy): latency is recorded, and the path, model, and secret are absent.
- `TestDecideAndIngestEmitMetrics` (spend): `governance.spend.decisions` and `governance.spend.usd` and the two spend spans.
- `TestEnforceEmitsSpanAndCounterWithoutCommandText` (enforce): span `enforcement.decide`, result `allow`, command text and secret absent from spans and logs.
- `TestStampKillReachesControlView` and `TestAPISpanAndKillMetric` (api): `traceparent` survives stamp and attach. `GET /healthz` produces an API span. A kill records the kill metric.
- `TestInstallWithoutCollectorStillPropagates`: a trace id is produced when no exporter endpoint is set.

`go test -count=1 -run TestOverhead -v` in `observability`:

```text
otel_overhead n=4000 noop_ns=5921 sdk_ns=6514 overhead_ns=593
--- PASS: TestOverhead (0.05s)
```

That is one span, one policy-latency record, and one enforcement count, in-memory SDK versus noop. It is not the HTTP smoke.

## Integration tests

`make integration` was not run. It needs `GOVERNANCE_TEST_DATABASE_URL`. The three-hop test below does not use Postgres.

The collector, Tempo, Loki, and Prometheus were started as local processes, not as Compose. The committed collector config was used. Tempo and Loki used the committed YAML with `/tmp/otelstack` data paths, and Tempo's OTLP port was 14317 on this host. A throwaway exporter sent one span, one log whose message was `kill engaged` and whose `prompt` attribute was `PROMPT-BODY-DO-NOT-EXPORT`, and one sample of each metric.

Collector internal series after that export:

```text
otelcol_receiver_accepted_spans{receiver="otlp",transport="grpc"} 1
otelcol_exporter_sent_spans{exporter="otlp_grpc/tempo",server_address="127.0.0.1",server_port="14317"} 1
otelcol_receiver_accepted_log_records{receiver="otlp",transport="grpc"} 1
otelcol_exporter_sent_log_records{exporter="otlp_http/loki",server_address="127.0.0.1",server_port="3100",url_path="/otlp/v1/logs"} 1
otelcol_exporter_sent_metric_points{exporter="prometheus"} 24
```

Prometheus 3.16.0 scraping `127.0.0.1:8889` (a one-off scrape config; the committed file targets `otel-collector:8889`, which this host does not resolve) returned:

```text
governance_policy_decision_latency_seconds_count{decision="allow",service_name="api"} 1
governance_enforcement_decisions_total{result="deny",service_name="api"} 1
governance_spend_usd_total{service_name="api"} 1.25
governance_killswitch_propagation_seconds_count{service_name="api"} 1
```

Tempo `GET /api/search?limit=5` then returned:

```text
traceID 2cf14b57ba11b70db775960a82ffc830
rootServiceName api
rootTraceName policy.evaluate
```

`GET /api/traces/2cf14b57ba11b70db775960a82ffc830` was 429 bytes. The span name is `policy.evaluate`, the resource attribute is `service.name=api`, and the body does not contain `PROMPT`.

Loki `GET /loki/api/v1/label/service_name/values` returned `api`. `query_range` for `{service_name="api"}` returned the line `kill engaged`. A search of the local backend logs for `PROMPT-BODY-DO-NOT-EXPORT` found no match. An instant Loki query returned HTTP 400, `log queries are not supported as an instant query type`. The range query is the one that returned the line.

Config checks, exit 0 unless noted:

```text
otelcol-contrib 0.166.0 validate   # no output
loki 3.6.23 -verify-config         # config is valid
tempo 2.10.10 -config.verify=true  # no output
prometheus 3.16.0                  # Completed loading of configuration file
                                   # for the committed prometheus.yaml
helm lint                          # 1 chart(s) linted, 0 chart(s) failed
```

The first collector config used `resource_to_telemetry_conversion`. Collector 0.166.0 rejected it because `exporter.prometheus.DisableResourceToTelemetryConversion` is on. The committed file uses `resource_constant_labels.included: ["service.name"]`. Exporter ids are `otlp_grpc/tempo` and `otlp_http/loki`. The aliases `otlp` and `otlphttp` started, and the collector logged that they are deprecated, so they were not kept.

## End-to-end tests

`TestTraceSpansConsoleAPIEndpoint` is in `console/otel_e2e_test.go` and ran as part of `go test` in the console module (`ok` in 0.397s on the last `make test`). It logs into the real console, posts the kill switch with a secret in the reason, and runs `endpoint/agent/runtime` against a test HTTP plane. That plane uses `observability.Wrap("api")` and stamps `TraceParent` the same way `Server.stampKill` does. The test waits until one trace id has components `console`, `api`, and `endpoint`, and it fails if the secret or `PROMPT` appears in the span text.

It does not call `api.Server` and it does not use Postgres. The database-backed stamp is `TestStampKillReachesControlView`.

## Live tests

No Datadog account, no Grafana process, and no Kubernetes cluster. Image tags were checked against Docker Hub before they were written: `otel/opentelemetry-collector-contrib:0.166.0`, `grafana/tempo:2.10.10`, `grafana/loki:3.6.23`, `prom/prometheus:v3.16.0`, `grafana/grafana:13.2.7`. The matching release binaries were what the local processes ran. The Grafana image was not started.

## User-perspective tests

An operator who points the API at the collector gets spans in Tempo, the six governance metrics on the collector's Prometheus port, and redacted logs in Loki. This run did that with local binaries and a throwaway exporter, not by clicking the Grafana dashboard. The dashboard queries are the names Prometheus returned.

## Performance

Smoke ceilings in `acceptance/perf/main.go`: decision p50 500 ms, p95 800 ms, p99 1000 ms, push 5000 ms, audit 5/s, kill p95 3000 ms.

SDK on (discard exporter, no collector), `pass: true`:

```text
decision requests=4590 errors=0 p50_ms=0.83 p95_ms=1.268 p99_ms=1.599
push endpoints=8 push_ms=3.657 ack_ms=7.359
audit appends=1343 seconds=1.000027056 per_sec=1342.9636647750858
kill samples=1 p95_ms=5.387
```

SDK disabled, `pass: true`:

```text
decision requests=4994 errors=0 p50_ms=0.762 p95_ms=1.141 p99_ms=1.529
push endpoints=8 push_ms=3.713 ack_ms=8.365
audit appends=1357 seconds=1.000507522 per_sec=1356.3116420028275
kill samples=1 p95_ms=5.438
```

Both are inside the ceilings. The two smokes are one second of decisions each. The p50 difference is 0.068 ms and the disabled run was slightly slower on push and kill, so this pair is not a stable overhead delta. The controlled overhead is the in-process line: 593 ns per operation at n=4000.

## Failures and negatives

- `make integration`, the browser `e2e`, `live-rig`, and `user-journeys` were not run on this machine.
- Grafana was not started, so the dashboard panels were not rendered.
- Compose and Helm were not applied. Helm was linted and templated.
- The three-hop test's API hop is the instrumented HTTP helper, not `api.Server` on Postgres.
- `traceparent` does not survive an API restart.
- An instant Loki query is the wrong API for this log and returned HTTP 400. The range query succeeded.
- The first Prometheus exporter config failed collector validate. The committed config is the one that validated and exported.
- CI results are not in this file yet.

## Evidence

The command output quoted above is from this machine on 2026-12-07. `acceptance/perf/out/results.json` held each smoke in turn and is gitignored. The SDK-on copy was saved only as process output, reproduced in the Performance section.
