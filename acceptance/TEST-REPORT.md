# TEST-REPORT

Package: acceptance
Component: WP0.5 component 11 — user-perspective testing and performance
Date: 2026-12-07
Commit: rebased onto `6877e88`. Journeys `a6918eb`, load generator `b96026d`. The timed runs below were taken before that rebase. The rebase did not change the journey script or the load generator. Conflicts in `.github/workflows/ci.yml`, `Makefile`, `README.md`, and `testrig/workflow_test.go` kept `live-rig` from main and `perf-smoke` plus `user-journeys` from this branch.

## Scope

Operator journeys through the installed product, and HTTP load against one API process. The journeys use `deploy/install.sh`, `deploy/install-endpoint.sh`, the control-plane HTTP API, `governance-hook`, `endpoint/agent/cmd/agent`, and the console in a browser. They do not import the store or the policy engine.

The design documents do not give numeric latency or throughput SLOs. Kill switch language is “effective in seconds”. Policy-push scale (“1,000+ concurrent connections”, and WP4’s 10k) is a later measurement, not a number this package claims. The floors in `acceptance/perf/main.go` are regression limits for one API process and one local Postgres, chosen so a decision that is no longer a short local call, a push or kill that is no longer “in seconds”, or an audit chain that cannot take a small team’s tool calls, fails the full run. Smoke ceilings are looser so a noisy CI runner fails when the path is broken, not when it is merely slow.

## Commands

Working directory `/agent/repos/agent-governance`. `go version go1.27.4 linux/amd64`. Python 3.12.3. Node from the journey’s Playwright run. golangci-lint 2.15.0.

```sh
make fmt-check
make lint
make test
bash acceptance/journeys/operator.sh
bash acceptance/perf/run.sh full
bash acceptance/perf/smoke.sh
```

`make integration` was not run for this report. GitHub Actions had not run this branch when these numbers were written.

Host for every command: Linux 6.12.115+, x86_64, `Intel(R) Xeon(R) Processor`, MemTotal 16387320 kB, 4 CPUs as reported by the load generator. Postgres for the load run: PostgreSQL 16.16 (Debian 16.16-1.pgdg13+1), container `postgres:16` on 127.0.0.1:54329. The API under load listened on 127.0.0.1:18080. Passwords for that database were `openssl rand -hex 16` inside `acceptance/perf/run.sh` and are not recorded.

## Unit tests

`make test` exited 0. `make fmt-check` exited 0. `make lint` exited 0 after the dead assignment was removed (see Failures).

New cases in that run:

- `services/api` `TestSpendRoutesAreMountedWhenConfigured` posts a budget and a decision on the mounted handler. `TestSpendRoutesAreAbsentUntilMounted` expects 404 for `POST /v1/budgets` when `Spend` is nil.
- `services/spend` `TestExamplePricingQuotesTheSampleModel`: one million input tokens of `example-fast` quote as 1_000_000 micros.
- `acceptance/perf` percentile tests for nearest-rank.
- `testrig` `TestCIWorkflow` requires jobs `perf-smoke` and `user-journeys`, and `TestPerfWorkflowIsManual` requires `workflow_dispatch` only, `contents: read`, and no password material in `perf.yml`.

This report does not recount every `--- PASS:` line in the existing modules.

## Integration tests

No Postgres integration suite (`make integration`) in this package’s run. The journey and the load generator are the process-boundary tests: they start Docker and talk to the published ports.

## End-to-end tests

`bash acceptance/journeys/operator.sh` exited 0. Each line is the script’s own `journey <name> pass` record from that run.

| Journey | Result | What the script checked |
|---|---|---|
| install | pass | `./deploy/install.sh`, then control-plane `/healthz` |
| enrol | pass | `install-endpoint.sh` mTLS heartbeat accepted; heartbeat with no client certificate rejected |
| inventory | pass | API lists harness family grok, version journey, on hostname `cursor` |
| policy_push | pass | receipt acked for endpoint `9c21ee32-998d-47c5-846e-7e997e63e001` |
| blocked_tool | pass | `governance-hook` denied `terraform destroy` and did not create the marker file |
| spend_cap | pass | `POST /v1/decisions` returned hold `cap_reached`; the hook then denied `git status` |
| mcp_deny | pass | unlisted MCP server `npx -y @evil/mcp` effect blocked, reason unknown |
| kill_switch | pass | endpoint session `e6706c56-8204-4267-a4dd-b36a2390139a` reached killed; a new session returned 409 |
| audit_chain | pass | `GET /audit/verify` ok; export of 18 entries links to the proof head. Actions present include `policy.create`, `policy.push`, `policy.ack`, `policy.decide.mcp`, `spend.budget_hold`, `kill.engage`, `harness.report` |
| console | pass | Playwright: inventory hostname, `grok journey`, audit search `policy.decide.mcp`, “Chain verified” |

Playwright, same run: `1 passed` (`tests/journey.spec.ts`, 436ms test, 869ms wall). The test also requires the spend page to say “amounts are not metered” and the kill page to say “machines are not stopped yet”. Those strings are product gaps, and the test fails if they disappear without a matching assertion change.

## Live tests

None. No cloud account, hosted model API, or vendor harness process was called. The agent that the kill switch stopped is `endpoint/agent/cmd/agent` started by the journey, not Claude Code, Cursor, Codex, OpenCode, or Antigravity.

## User-perspective tests

The ten journeys above are the user-perspective set. Inputs are the install script, the endpoint CLI, HTTP, the hook binary, and the console. The spend cap and the kill switch are not driven from the console pages, because those pages do not call the control plane (see gaps). The console test only confirms what those pages currently show.

## Performance

Commands, in order, after the binary-pid fix described under Failures:

```sh
bash acceptance/perf/run.sh full
bash acceptance/perf/smoke.sh
```

Both exited 0. `run.sh` writes `acceptance/perf/out/env.json` and `results.json` (gitignored). Load is HTTP only.

Environment printed by the script:

```json
{
  "go": "go version go1.27.4 linux/amd64",
  "python": "3.12.3",
  "uname": "Linux-6.12.115+-x86_64-with-glibc2.39",
  "machine": "x86_64",
  "cpu_model": "Intel(R) Xeon(R) Processor",
  "mem_total": "16387320 kB",
  "postgres": "postgres (PostgreSQL) 16.16 (Debian 16.16-1.pgdg13+1)"
}
```

Full (`mode=full`, 20 workers, 5s decisions, N=50, 3s audit, 20 kill samples). Ceilings are maximums except audit, which is a minimum rate.

| Section | Measured | Floor in `floors("full")` | Pass |
|---|---|---|---|
| decision p50 / p95 / p99 | 2.247 / 2.937 / 4.461 ms (43211 requests, 0 errors) | 25 / 80 / 150 ms | pass |
| push | push 7.274 ms, ack 27.505 ms, 50 of 50 receipts | push ≤ 3000 ms | pass |
| audit | 5063 appends in 3.000618898 s = 1687.32/s, verify ok | ≥ 40/s | pass |
| kill p50 / p95 / p99 | 2.829 / 4.411 / 5.456 ms (20 samples) | p95 ≤ 1000 ms | pass |

Smoke (`mode=smoke`, 4 workers, 1s decisions, N=8, 1s audit, 1 kill sample):

| Section | Measured | Floor in `floors("smoke")` | Pass |
|---|---|---|---|
| decision p50 / p95 / p99 | 0.487 / 0.718 / 0.97 ms (7837 requests, 0 errors) | 500 / 800 / 1000 ms | pass |
| push | push 2.903 ms, ack 7.408 ms, 8 of 8 receipts | push ≤ 5000 ms | pass |
| audit | 1675 appends in 1.000121945 s = 1674.80/s, verify ok | ≥ 5/s | pass |
| kill p95 | 4.013 ms (1 sample; p50 and p99 are the same sample) | ≤ 3000 ms | pass |

Push time is the `POST` that creates the fan-out. Ack time is the concurrent receipt posts that follow it. Kill time is from `POST /kills` until the in-flight long-poll (`wait_ms=4000`) returns the block. It is not a measurement of a harness process exiting.

These numbers are one machine, one API process, loopback. They are not the design’s 1,000-connection story and not WP4’s 10k connections. The manual workflow `.github/workflows/perf.yml` runs `bash acceptance/perf/run.sh` with input `full` (default) or `smoke`. That workflow was not dispatched. CI runs only `acceptance/perf/smoke.sh`.

## Failures and negatives

- First `make lint` on this tree failed in `acceptance/perf/main.go:308` (`ineffassign` on `killID = ""`). The assignment was removed. The following `make lint` reported 0 issues in every module, including `acceptance/perf`.
- An earlier full load run, before `run.sh` was changed to `go build` a binary, left the `go run` child listening on 127.0.0.1:18080 after the wrapper was killed. The next start logged `bind: address already in use`, and `POST /v1/tenants` returned 500 against a database that had already been removed. The numbers in Performance are from the later runs, after the script records the binary’s pid. Both of those later runs exited 0.
- On this VM, before the journey recorded above, a compose install left the API unhealthy: dial to Postgres timed out while `iptables-legacy` FORWARD was DROP. `sudo iptables-legacy -P FORWARD ACCEPT` is a host change, not a repository change. `deploy/TEST-REPORT.md` already records the same host issue. The journey in this report was run after that change and passed. The product scripts do not set iptables.
- `make integration` was not re-run.
- GitHub Actions run `47755561981` is the pre-rebase head `6df4051`, not this rebased head.
- Run `47838023728` on `5eb197b` failed `perf-smoke` and `ci-gate`. Every other check passed, including `user-journeys` and GitGuardian. `psql` hit `the database system is shutting down`: the Postgres image accepts connections, initializes, and restarts, and `pg_isready` was true during the first server. `acceptance/perf/run.sh` now waits for the second ready line and retries the role.
- Console spend does not show the ledger. Console kill does not call the control-plane kill API. `install-endpoint.sh` does not install `governance-hook` or start the kill poller; the journey builds and starts those binaries itself. The endpoint agent does not pull policy; the journey writes the version JSON and points the hook at that file. The spend ledger is process memory and is empty after a restart. N=50 HTTP receipts are not 1,000 concurrent gateway connections. No live coding-agent process was killed.

## Evidence

Journey summary printed by `acceptance/journeys/operator.sh` (exit 0):

```text
install	pass	control plane healthz ok
enrol	pass	mTLS heartbeat accepted and anonymous heartbeat rejected
inventory	pass	API lists grok journey on cursor
policy_push	pass	receipt acked for endpoint 9c21ee32-998d-47c5-846e-7e997e63e001
blocked_tool	pass	governance-hook denied terraform destroy
spend_cap	pass	decision hold and hook denied after the cap
mcp_deny	pass	unlisted MCP server blocked
kill_switch	pass	endpoint session e6706c56-8204-4267-a4dd-b36a2390139a killed and new sessions blocked
audit_chain	pass	verify ok and export links match the head
console	pass	inventory and audit chain visible; spend ledger and console kill are still local gaps
```

Playwright on that run: `✓ 1 tests/journey.spec.ts:11:1 › installed console shows inventory and a verified audit chain (436ms)` and `1 passed (869ms)`.

Full and smoke JSON are the objects quoted under Performance. Re-run with `bash acceptance/perf/run.sh full` and `bash acceptance/perf/smoke.sh`. Results land in `acceptance/perf/out/`, which is gitignored, so a reviewer regenerates them rather than reading a committed artifact.
