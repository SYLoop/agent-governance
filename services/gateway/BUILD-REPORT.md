# BUILD-REPORT

Package: kill switch and redacted event stream (`contracts/control`, `contracts/redact`, `services/store`, `services/api`, `services/gateway`, `endpoint/agent`)
Component: WP0.5 component 5 — kill switch and redacted event streaming
Date: 2026-12-06
Commit: `5289347b143b28ee6bedf7cfc374c536939ecf30` on `wp05-kill-switch`, which merges `origin/main` `ccd6bf9` and waits for the kill-block file to match status. The implementation of the kill switch itself is `d85b7f951e574ae5e677af1e510e875e92075102`.

## What was built

A kill switch at tenant, endpoint, and harness-session scope, and a redacted event stream from the endpoint agent to the control plane.

Later components can rely on:

- `POST /v1/tenants/{tenantID}/kills` with `scope` of `tenant`, `endpoint`, or `session`. Engaging an active `(tenant, scope, scope_id)` again returns the same command and does not append a second `kill.engage` audit row. `POST .../kills/{killID}/release` clears it. A second release does not append a second `kill.release` row.
- Tenant and endpoint scope stop every running session on the affected endpoints and reject new sessions with HTTP 409 `blocked`. Session scope stops that session only and does not block other sessions.
- `GET .../endpoints/{endpointID}/control?wait_ms=` is the down channel. It returns immediately when an unacked command or an active block exists. Otherwise it waits, up to 20s, and wakes when a kill is engaged or released. `services/gateway.Hub` is the in-process wake. A notify that lands between the database read and the wait is not missed: the handler samples a generation counter first.
- `POST .../kill-acks` marks sessions killed by the command's scope, not by the client's list. A repeat ack does not append a second `kill.ack` row. The audit payload records `latency_seconds` as `max(0, stopped_at - issued_at)` and the client-reported ids separately.
- `POST .../events` stores a batch. Payloads are redacted again on ingest. A repeated event id stores nothing (`ON CONFLICT DO NOTHING`). `GET .../events` lists them.
- `endpoint/agent/cmd/agent` polls that control URL, stops the sessions it opened, and refuses new ones while a tenant or endpoint block is in effect. It writes `state-dir/kill-block.json` (tenant, endpoint, and killed session ids). `endpoint/agent/cmd/agentctl stop` stops local sessions immediately, blocks new ones, and queues an engage plus ack with reason `agentctl stop`.
- `governance-hook` reads that file when `GOVERNANCE_KILL_FILE` is set, before policy. A tenant or endpoint block denies every tool call. A listed session id denies that session. A missing or unreadable file denies the call. The decision is audited as `enforcement.decision` with `decided_by` `kill`. The hook does not consult the file unless the variable is set, so existing hook installs keep their previous behavior.
- `contracts/redact` replaces matched secrets and PII with `[REDACTED]` before an event is written to `state-dir/outbox.jsonl` (mode `0600`) or sent. The control plane redacts again, including kill reasons.
- The outbox is a FIFO that survives a process restart. Event ops cap at 1000 (configurable). At the cap, a tool-call event returns HTTP 429. Kill acks and local-stop reports can still queue, up to 64 past the event cap. Flush retries with backoff from 20ms to 1s.

Row level security covers `harness_sessions`, `kill_switches`, `kill_deliveries`, and `session_events`. Every kill engage, release, and first ack is an audit row on the existing hash chain.

## Commands

Working directory: repository root, except the latency command. Toolchain: `go1.27.4 linux/amd64`, golangci-lint `v2.15.0`, PostgreSQL 16.15 on `127.0.0.1:5432`.

```sh
make fmt-check
make lint
make test
GOVERNANCE_TEST_DATABASE_URL=postgres://governance:governance@127.0.0.1:5432/governance?sslmode=disable make integration
```

Latency (this is the run whose numbers are in `TEST-REPORT.md`):

```sh
cd services/api
GOVERNANCE_TEST_DATABASE_URL=postgres://governance:governance@127.0.0.1:5432/governance?sslmode=disable \
  go test -tags integration -count=1 -timeout 180s -run TestE2EKillPropagationLatencyAndAgentctl -v .
```

Pass/fail counts came from the same tests with `-json` (`go test -count=1 -json ./...` in each `go.work` module, and the same with `-tags integration`).

## Test results

All four commands exited 0. `make lint` reported `0 issues` in every module. `make test` is 116 pass, 0 fail. `make integration` is 128 pass, 0 fail (that count includes the unit tests, because `-tags integration` does not exclude them). The latency run printed:

```text
KILL_LATENCY n=50 p50_ms=11.703 p95_ms=12.623 max_ms=12.901
```

Measured again after merging `origin/main` `ccd6bf9` (self-host install and endpoint enrolment) on top of `6869a1a`.

Detail, including the two failures that were fixed before this green run, is in `services/gateway/TEST-REPORT.md`.

## Evidence

- `services/gateway/TEST-REPORT.md`
- `services/api/e2e_kill_test.go` builds `services/api/cmd/controlplane`, `endpoint/agent/cmd/agent`, and `endpoint/agent/cmd/agentctl` and runs them as processes.
- GitHub Actions run `47689830028` on pull request #8, event `pull_request`, head `5289347b143b28ee6bedf7cfc374c536939ecf30`: conclusion `success`. https://github.com/yansigit/agent-governance/actions/runs/47689830028
  - `format` success, https://github.com/yansigit/agent-governance/actions/runs/47689830028/job/146209518122
  - `lint` success, https://github.com/yansigit/agent-governance/actions/runs/47689830028/job/146209518219
  - `unit-tests` success, https://github.com/yansigit/agent-governance/actions/runs/47689830028/job/146209518134
  - `integration-tests` success, https://github.com/yansigit/agent-governance/actions/runs/47689830028/job/146209518025
  - `e2e` success, https://github.com/yansigit/agent-governance/actions/runs/47689830028/job/146209518069
  - `install-e2e` success, https://github.com/yansigit/agent-governance/actions/runs/47689830028/job/146209517825
  - `ci-gate` success, https://github.com/yansigit/agent-governance/actions/runs/47689830028/job/146210650651
  - GitGuardian Security Checks success, no secrets detected. https://github.com/yansigit/agent-governance/runs/146209521613
- The merge commit before the seed fix, run `47660406572` on head `131e53f2e51b7889c2a9e3ccbc1e5df1b1797226`, failed `e2e` and `ci-gate`. `format`, `lint`, `unit-tests`, and `integration-tests` passed. The console seed could not truncate `tenants` while the kill tables referenced it. https://github.com/yansigit/agent-governance/actions/runs/47660406572

## Honest negatives

This does not stop a real Claude Code, Cursor, Codex, OpenCode, or Antigravity process. The agent tracks sessions opened through its loopback API. Live kill of a real harness is component 10.

The design's endpoint channel is a persistent mTLS stream. This package is HTTP long-poll down and HTTP POST up. NATS is not wired. `X-Tenant-ID` plus `X-Actor` is the only authorization on the control-plane kill routes. There is no role check on who may kill.

The console kill page on main is a different switch. It stores one in-memory state per tenant, with scopes `tenant`, `user`, and `endpoint`, and appends its own `kill.engage` / `kill.release` row. It does not call `POST /v1/tenants/{id}/kills`. Wiring it through would collapse that one-switch model onto the control plane's many active switches and would invent a `user` scope this API does not have. The page text now says it does not call the control-plane API. The phrase the console browser test looks for, "machines are not stopped yet", is still on the page. The console seed wipe truncates `session_events`, `kill_deliveries`, `kill_switches`, and `harness_sessions` before `tenants`, because those tables reference `tenants`. Without that, `make e2e` cannot start.

Events are the caller's JSON after redaction. This package does not extract command class, paths, model, token usage, or cost, and it does not strip prompt text or file contents as a class. A caller that puts a prompt in the payload will store that prompt, minus any substring that matches the secret and PII patterns. Hooks that would decide what is metadata are a later component.

`session.start` and `session.stop` are events. When the event cap is full they are dropped; the session and the kill still proceed. An agent restart drops the in-memory session table. The outbox remains. A tenant or endpoint ack after restart still marks that endpoint's running control-plane sessions killed, but there is no local process left to signal.

A local `agentctl stop` stays blocked if every later control snapshot is older than the stop. A snapshot taken after the stop, with no block, clears it — including when the switch was released before this process observed it. That second case was a bug in the first e2e run; see the test report.

Unacked delivery rows for a released command stay in `kill_deliveries`. The control view hides them. `ControlView.AsOf` is the control plane's wall clock, not the database clock.

The latency number is one agent and one control plane on localhost, N=50 after one warmup. It is not a fleet measurement.

## Out of scope

Component 10's live harness kill. Spend tracking, the MCP allowlist, enforcement, the console, and the self-host install are on main and are merged into this branch. The compose and Helm `api` container is `controlplane`, so the kill-switch routes and the session-event tables ship with that process. There is no separate kill-switch service. `deploy/install-endpoint.sh` enrols and heartbeats. It does not start `endpoint/agent/cmd/agent`, because that poller calls the API with `X-Tenant-ID` and is not the mTLS enrolment channel. The hook consults a kill only through `GOVERNANCE_KILL_FILE`. Shared contracts added here are `contracts/control` and `contracts/redact`. Schema changes are the kill and session-event tables and their grants. `kill.engage`, `kill.release`, and `kill.ack` are rows on the same hash chain as the other control-plane mutations.
