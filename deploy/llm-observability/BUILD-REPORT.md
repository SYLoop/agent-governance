# BUILD-REPORT — WP3b: LLM tracing and token cost (control-plane side)

Design: `docs/design-unified-product-build.md`, "WP3b — LLM tracing and token cost"
Branch: `feat/wp3b-llm-cost`. Companion: SYLoop/platform-labs `feat/wp3b-llm-tracing`
(the instrumented LangGraph service; its `agentic-retrieval-platform/BUILD-REPORT.md`
has the end-to-end run and the evidence files).
Date: 2026-12-11. Host: gpu-server, all in containers.

## What was built

| Path | What |
|---|---|
| `contracts/harness/harness.go` | SDK agent families (`langgraph`) and `LookupUsage()`. A server-side agent can report usage and be budgeted, but it is **not** added to `All()`, so the endpoint inventory scan is unchanged |
| `services/spend/service.go` | Usage, decisions and harness budgets resolve harness ids through `LookupUsage` |
| `deploy/pricing/llm-pricing.json` | Pricing table for the compose stack (`GOVERNANCE_PRICING_FILE`): the self-hosted `qwen2.5-0.5b-instruct` at a shadow price ($0.10 / $0.40 per M input/output tokens) plus the two example models |
| `deploy/helm/agent-governance/files/otel/alerts.yaml` | Prometheus rules: `llm:cost_usd_per_hour:rate5m`, `LLMCostRateSpike` (> 0.05 USD/h and 3x the previous hour, for 1m), `LLMBudgetWarn`, `LLMBudgetHold` (from `governance_spend_decisions_total`; also catches a counter born inside the window) |
| `deploy/helm/agent-governance/files/otel/grafana/dashboards/llm-cost.json` | Grafana "LLM tracing and token cost": cost/calls/tokens, firing alerts, cost per hour by model, cost by user, tokens per minute by model and direction, p50/p95 model latency, cost per session p50/p95, budget decisions, evaluation scores, Tempo session table |
| `deploy/helm/agent-governance/files/otel/collector.datadog.yaml`, `deploy/compose.datadog.yaml` | Optional fan-out of the same OTLP stream to Datadog: traces to the OTLP intake with LLM Observability conversion (`dd-otlp-source: llmobs`, `DD-LLMObs-Enabled`, `dd_llmobs_enabled` resource attribute), traces and metrics to APM/metrics with the `datadog` exporter; GenAI content attributes/events deleted before export |
| `deploy/compose.yaml`, Helm `templates/otel.yaml`, `files/otel/prometheus.yaml` | Mount the rules and the dashboard, pricing file for the API |

## What was actually run

- `go test ./contracts/harness/... ./endpoint/agent/inventory/... ./services/spend/... ./services/policy/...` (golang:1.27-bookworm): all `ok`, including the new `TestSDKFamiliesAreUsageOnly` and `TestSDKHarnessUsageIsPricedAndBudgeted`.
- `promtool check rules alerts.yaml`: 4 rules, SUCCESS. `otelcol-contrib validate` on the Datadog config: rc 0. `helm lint`: 0 failed; `helm template` renders `alerts.yaml` and `llm-cost.json` into the ConfigMaps (both parse).
- Compose stack (`postgres api otel-collector tempo loki prometheus grafana`) with the instrumented RAG service and vLLM on the GPU: spend priced every call (`{"cost_usd":"0.000052","priced":true,"harness_id":"langgraph"}` for 440+21 tokens), harness budget went allow → warn → hold, and Prometheus showed `LLMCostRateSpike`, `LLMBudgetWarn`, `LLMBudgetHold` in state `firing` (evidence in platform-labs `agentic-retrieval-platform/docs/evidence/wp3b-llm-tracing/`).
- Control-plane spans (`spend.decide`, `spend.ingest`) join the agent's trace through W3C `traceparent`.
- Datadog overlay ran against a trial account (datadoghq.com): collector reported "API key validation successful" and no export errors. Checked through the Datadog API (read-only app key): APM has the spans with all `gen_ai.*`/cost attributes; LLM Observability converted the eval sessions into `agent` / `llm` / `workflow` spans with model, provider and token counts. Full map / no-map table: platform-labs `agentic-retrieval-platform/BUILD-REPORT.md` and `docs/evidence/wp3b-llm-tracing/datadog-check.txt`.

## Not done

- Datadog: traces whose root is the FastAPI HTTP span did not appear in LLM Observability (eval traces with an `invoke_agent` root did); evaluation span events are not mapped to LLM Obs evaluations; our priced cost is not LLM Obs cost. Checked by API only, not in the web UI.
- No Alertmanager receiver; "fired" = Prometheus `firing`.
- Grafana-managed alert rules were not used; the rules are Prometheus rules so the Helm and compose paths share one file.
