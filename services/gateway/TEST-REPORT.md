# TEST-REPORT

Package: kill switch and redacted event stream (`contracts/control`, `contracts/redact`, `services/store`, `services/api`, `services/gateway`, `endpoint/agent`)
Component: WP0.5 component 5 — kill switch and redacted event streaming
Date: 2026-12-06
Commit: `5289347b143b28ee6bedf7cfc374c536939ecf30` on `wp05-kill-switch`, which merges `origin/main` `ccd6bf9` and waits for the kill-block file to match status. The kill-switch implementation is `d85b7f951e574ae5e677af1e510e875e92075102`.

## Scope

Unit, integration, and process-level end-to-end tests for kill propagation, offline buffering, and redaction. Live kill of a real harness process is component 10 and was not run. GitHub Actions on pull request #8 is recorded below for head `5289347b143b28ee6bedf7cfc374c536939ecf30`. A later docs commit that only records those URLs does not, by itself, re-prove the Go tests.

## Commands

Working directory: repository root unless noted. Toolchain: `go1.27.4 linux/amd64`. golangci-lint `v2.15.0`. PostgreSQL 16.15, database `governance`, role `governance` for admin and `governance_app` created by `store.PrepareAppRole`.

```sh
make fmt-check
make lint
make test
GOVERNANCE_TEST_DATABASE_URL=postgres://governance:governance@127.0.0.1:5432/governance?sslmode=disable make integration
```

Counts below are from `go test -count=1 -json ./...` in each `go.work` module, and the same command with `-tags integration`. `make integration` itself prints package `ok` lines and hides passing test stdout, so the latency line is from:

```sh
cd services/api
GOVERNANCE_TEST_DATABASE_URL=postgres://governance:governance@127.0.0.1:5432/governance?sslmode=disable \
  go test -tags integration -count=1 -timeout 180s -run TestE2EKillPropagationLatencyAndAgentctl -v .
```

`make fmt-check`, `make lint`, `make test`, and `make integration` all exited 0 on the final run. `make lint` printed `0 issues` for every module.

The golangci-lint v2.15.0 install script rejected the release tarball: it compared the tarball sha256 to the `.tar.gz.sbom.json` checksum (`e93bc05e...`) instead of the tarball checksum. The tarball downloaded from the v2.15.0 release matches the published checksum `9b7fe6a6bf6334b98decf8d86b11415ea7889afdabdd1959fdce23af2a9ebcea`. That binary is what `make lint` ran.

## Unit tests

`go test -count=1 -json ./...` across every module, after merging `origin/main` `6869a1a`: 361 pass, 0 fail, 0 skip. That count includes the modules main added (spend, enforcement, console). The table lists the kill-switch tests, not every test in those modules.

New tests in that set:

| Test | What it asserts |
|---|---|
| `contracts/control` `TestParseScope`, `TestValidKind` | Only `tenant`, `endpoint`, and `session`, and the three event kinds, are accepted. |
| `contracts/redact` `TestTextLeavesBenign` | "token count is 4096", "the password policy requires 12 characters", "api_key is not set", a bare `Bearer`, `AKIA1234`, `sk-short`, a path, a model name, an https URL with no userinfo, `user@localhost`, `2026-12-06`, port `8080`, a sha256 fragment, and Luhn-failing `4242424242424241` are unchanged. |
| `contracts/redact` `TestTextRedactsSecretsAndPII` | AWS access key and secret, `ghp_` / `github_pat_` / `glpat-` / `xoxb-`, `sk-` and `sk-ant-`, a JWT, a PEM private key, `password=` / `api_key:` / `token=` assignments, an email, an SSN, Visa `4111111111111111` and the spaced form, US phones, and URL userinfo. The host of the URL is kept. |
| `contracts/redact` `TestJSONRedactsValuesAndKeepsBenign` | Sensitive JSON keys are replaced. A numeric `token` that is not secret-shaped, and `token_count`, stay. |
| `endpoint/agent/stream` `TestBackpressureKeepsOrderAndAllowsControl` | The event cap returns `ErrBackpressure` and still accepts an ack. Order is FIFO. |
| `endpoint/agent/stream` `TestReopenKeepsRedactedBytes` | The outbox file reloads after `Open`. |
| `endpoint/agent/runtime` `TestPendingBlockIgnoresStaleClear` | A snapshot from before a local stop does not clear it. A stale snapshot does not drop a block the server already confirmed. A later empty snapshot does. |
| `endpoint/agent/runtime` `TestPendingBlockClearsOnceControlPlaneMovesOn` | A snapshot newer than the local stop, with no block, clears a pending block the server never echoed. |
| `endpoint/agent/runtime` `TestAgentStopsSessionAndBlocksUntilRelease` | A fake control plane's endpoint kill stops the local session and blocks a new one until release. `state-dir/kill-block.json` lists the killed session, then sets the endpoint flag, then clears both flags after release. |
| `endpoint/agent/enforce` `TestEnforceKillDeniesBeforePolicy` | With `GOVERNANCE_KILL_FILE` set, a listed session is denied before policy (`decided_by` `kill`) and audited. A different session is allowed by policy. A missing file denies the call with reason `kill switch could not be read`. |
| `endpoint/agent/runtime` `TestAgentRedactsBeforeSendAndBuffersOffline` | Bodies the fake control plane receives do not contain the secret. While the fake plane returns errors, the event stays queued and the on-disk outbox does not contain the secret. Benign text is still present. |
| `endpoint/agent/runtime` `TestEventBackpressureLeavesKillQueueable` | Filling the event cap rejects another event and still accepts a kill ack. |
| `services/gateway` `TestHubWakesWaiter`, `TestHubWaitSeesNotifyThatAlreadyHappened` | `Wait` returns on `Notify`, and a notify that happened before `Wait` is visible via the generation counter. |

## Integration tests

`go test -tags integration -count=1 -json ./...`: 451 pass, 0 fail, 0 skip. Those 451 include the 361 unit tests. The build-tagged tests are the ones that already existed on main (registry, policy, audit, spend, console, enforcement) plus these kill-switch tests:

| Test | What it asserts |
|---|---|
| `services/store` `TestKillAndEventsStayInsideTenant` | Tenant B's `CountVisible` is 0 for `kill_switches`, `kill_deliveries`, `harness_sessions`, and `session_events` that belong to tenant A. Opening a session on A's endpoint as B is not found. A's audit chain verifies. |
| `services/api` `TestKillSwitchBlocksAndAudits` | Session kill stops one session and leaves another running, and does not block a new session. Endpoint kill blocks that machine only. A duplicate engage does not add a second `kill.engage`. Tenant kill fans out to both endpoints and blocks a new session. Release is idempotent in the audit log. `audit/verify` succeeds. |
| `services/api` `TestKillLongPollWakes` | A control poll waiting up to 4s returns in under 1s after engage, with the endpoint command. |
| `services/api` `TestEventIngestRedactsAndKeepsBenign` | A direct post of an AWS-shaped key and `password` is stored redacted. "token count is 4096", "password policy", a path, and `4242424242424241` remain. Replaying the same event id stores 0. Another tenant gets 404 for the events and an empty kill list. |

## End-to-end tests

Both are real OS processes: `controlplane`, `endpoint-agent`, and `agentctl`. They use the same Postgres as the integration tests. Both passed in the final `make integration` (the api package took 7.097s) and in the focused `-v` run below.

`make e2e` is the console Playwright walkthrough, a separate job from these process tests. Locally, after the seed fix below, `npx playwright test` in `console/e2e` passed 3 tests (admin, approver, auditor). The kill page still shows the sentence that test looks for: "machines are not stopped yet".

`TestE2EKillPropagationLatencyAndAgentctl`

One warmup kill, then 50 measured kills. The clock starts when the test calls `POST /v1/tenants/{id}/kills` and stops when the agent's `GET /v1/status` shows that session `killed`. The ack round-trip is not included. Percentile is nearest-rank: rank `ceil(p/100*n)`. The test fails if p95 is over 2s.

Final measurement, 2026-12-06, localhost:

```text
KILL_LATENCY n=50 p50_ms=11.703 p95_ms=12.623 max_ms=12.901
--- PASS: TestE2EKillPropagationLatencyAndAgentctl (5.94s)
```

The same test then engages an endpoint kill, observes every local session stopped and a new session rejected with 409, releases it, and opens a session again. `agentctl stop` stops the local sessions, and the control plane's audit log contains `kill.engage` with reason `agentctl stop`. After that kill is released, a new session opens.

`TestE2EOfflineBufferRedactionAndDelayedKill`

The agent talks to the control plane through a reverse proxy. The test records request bodies. An event whose payload contains an AWS-shaped key, `password`, "token count is 4096", and "the password policy requires 12 characters" is stored on the control plane without the key or the password, and the proxy capture does not contain them either. The benign sentences are on the wire.

The proxy then closes in-flight connections and refuses new ones. A second event is accepted locally. `state-dir/outbox.jsonl` contains the benign marker and does not contain the key. The control plane does not have that event while the proxy is down. The session opened before the cut stays `running` after an endpoint kill is engaged on the control plane. When the proxy allows traffic again, the session is `killed`, the endpoint reports blocked, and the buffered event arrives redacted.

## Live tests

No test talked to a cloud account, a model API, or a real harness process. Component 10 is the live check that a kill stops Claude Code, Cursor, Codex, OpenCode, or Antigravity. This package never starts those processes. PostgreSQL for the local integration run was on this machine.

GitHub Actions executed `.github/workflows/ci.yml` on pull request #8. Run `47689830028` (event `pull_request`, head `5289347b143b28ee6bedf7cfc374c536939ecf30`) concluded `success`: `format` https://github.com/yansigit/agent-governance/actions/runs/47689830028/job/146209518122, `lint` https://github.com/yansigit/agent-governance/actions/runs/47689830028/job/146209518219, `unit-tests` https://github.com/yansigit/agent-governance/actions/runs/47689830028/job/146209518134, `integration-tests` https://github.com/yansigit/agent-governance/actions/runs/47689830028/job/146209518025, `e2e` https://github.com/yansigit/agent-governance/actions/runs/47689830028/job/146209518069, `install-e2e` https://github.com/yansigit/agent-governance/actions/runs/47689830028/job/146209517825, `ci-gate` https://github.com/yansigit/agent-governance/actions/runs/47689830028/job/146210650651. Run page: https://github.com/yansigit/agent-governance/actions/runs/47689830028. GitGuardian Security Checks succeeded and reported no secrets: https://github.com/yansigit/agent-governance/runs/146209521613. The install merge before the file wait failed `unit-tests` (run `47689401876`). The `release` workflow was not triggered.

## User-perspective tests

An operator with the HTTP API can engage a kill at each scope, see it on the endpoint's control poll, and see `kill.engage`, `kill.release`, and `kill.ack` in the audit log. A person on the machine can run `agentctl stop` and see local sessions stop without waiting for the control plane; the control plane records the stop once the outbox flushes. A disconnected machine keeps events on disk, redacted, and applies the kill after reconnect. The console has a kill page. That page does not call this API. The browser walkthrough still reads "machines are not stopped yet".

## Performance

The only performance claim is the kill latency above: p50 11.703 ms, p95 12.623 ms, max 12.901 ms, N=50, one warmup, one agent, one control plane, localhost, PostgreSQL on the same machine, after merging `origin/main` `ccd6bf9`. The test's own ceiling is p95 under 2 seconds. This is not a multi-agent or multi-host number.

## Failures and negatives

Two failures happened before the green run. They are fixed in this tree. The commands in this report were re-run after the fixes.

1. `make integration` failed to compile `services/api`. `e2e_kill_test.go` declared `percentile`, which `integration_test.go` already uses for policy-push samples, and it still referenced a removed variable `left`. Renamed the helper to `durationPercentile` and removed the reference. The next compile succeeded.
2. `TestE2EKillPropagationLatencyAndAgentctl` failed after the latency section, at the `agentctl stop` release, with `timeout` (3s). The kill latency had already printed `n=50 p50_ms=11.620 p95_ms=12.200 max_ms=12.311`. Cause: `agentctl stop` sets a local pending block, and a control snapshot that had never shown that block left it pending forever. The test released the server switch before the agent polled, so the agent never observed the block and never cleared it. `Table.applyOne` now clears a pending block when the snapshot is newer than the local stop and the server has no block. A snapshot from before the stop still does not clear it (`TestPendingBlockIgnoresStaleClear` still passes). The rerun passed, including `agentctl stop`.

`TestE2EOfflineBufferRedactionAndDelayedKill` passed on the first run that compiled. The reverse proxy logged `http: proxy error: context canceled` when the test closed its connections. The agent's `ErrorLog` is now discarded so a passing run stays quiet. That log was not a test failure.

3. GitHub Actions run `47660406572` on the merge commit failed `e2e` and `ci-gate`. `format`, `lint`, `unit-tests`, and `integration-tests` passed. The console seed runs `TRUNCATE` on `tenants` while `harness_sessions`, `kill_switches`, `kill_deliveries`, and `session_events` reference that table, so Postgres returned `cannot truncate a table referenced in a foreign key constraint`. `console/cmd/console` now truncates those four tables first, the same order as `store.Truncate`. The local Playwright rerun passed 3 tests.

4. Run `47689401876` on the install merge failed `unit-tests` and `ci-gate`. `format`, `lint`, `integration-tests`, `e2e`, and `install-e2e` passed. `TestAgentStopsSessionAndBlocksUntilRelease` read `kill-block.json` in the gap after the in-memory block cleared and before `publishBlock` replaced the file, and reported `Endpoint:true`. The test now waits until the file matches the status. Thirty local repeats passed.

Not covered, and still true after the green run:

- No real harness process is killed. Component 10.
- No fleet, no remote host, no TLS, no mTLS. The latency number is localhost only.
- Prompt text and file contents are not classified. Only the secret and PII patterns are removed. A prompt that contains none of those patterns would be stored.
- A full event buffer drops `session.start` and `session.stop`. The kill ack is still queued.
- Authorization is the tenant header and a free-form actor string. No RBAC role is checked.
- The console kill page is not the control-plane kill API. It still stores one in-memory switch (scopes `tenant`, `user`, `endpoint`) and writes its own audit row. Connecting them is not a small change: the console has a `user` scope this API does not, and one switch per tenant rather than many active switches.
- `governance-hook` denies a tool call before policy when `GOVERNANCE_KILL_FILE` points at `kill-block.json`. `TestEnforceKillDeniesBeforePolicy` covers a listed session, a different session that policy allows, and a missing file (fail closed). The agent test checks the file after a session kill, an endpoint block, and a release. The hook does not read the file unless the variable is set.
- The compose and Helm install run `controlplane`, which serves the kill routes and migrates the kill tables. `install-endpoint.sh` does not start the kill poller. This machine has no Docker, so `make install-e2e` was not run here. CI runs that job.

## Evidence

Final latency stdout:

```text
=== RUN   TestE2EKillPropagationLatencyAndAgentctl
KILL_LATENCY n=50 p50_ms=11.703 p95_ms=12.623 max_ms=12.901
    e2e_kill_test.go:62: KILL_LATENCY n=50 p50_ms=11.703 p95_ms=12.623 max_ms=12.901
--- PASS: TestE2EKillPropagationLatencyAndAgentctl (5.94s)
PASS
ok  	github.com/yansigit/agent-governance/services/api	5.966s
```

Final suite: `make fmt-check` exit 0, `make lint` exit 0 with `0 issues` per module, `make test` exit 0, `make integration` exit 0. JSON totals: unit 116 pass / 0 fail; `-tags integration` 128 pass / 0 fail.

GitHub Actions run `47621595391` on pull request #8 (`pull_request`, head `b9fbba2ba205e9decf7a468c6397b59903444103`) concluded `success` for `format`, `lint`, `unit-tests`, `integration-tests`, and `ci-gate`. https://github.com/yansigit/agent-governance/actions/runs/47621595391. GitGuardian succeeded with no secrets found. `release` was not in the run. That Actions run is CI for `b9fbba2`. The commit that records this URL is a docs follow-up and does not, by itself, re-prove the Go tests.
