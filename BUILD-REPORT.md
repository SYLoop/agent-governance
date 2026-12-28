# BUILD-REPORT

Package: repository root
Component: WP0.5 component 12 of 12 — release gates and the component rollup
Date: 2026-12-07
Commit: gate commits `c32cfd2`, `b62526e`, `16a582e`, and rollup `caa7af2` on `wp05-gates-report`. Pull request [#14](https://github.com/yansigit/agent-governance/pull/14). Not merged. `main` at the branch point is `304c8de278d68ddf8ef910793c04aa6072983a7a`. CI evidence is run [47875843109](https://github.com/yansigit/agent-governance/actions/runs/47875843109) on `bf8d13818c80092fe8e5d4b99b88b2577afa24b7`. The commit that records this URL does not re-run those tests by itself.

## What was built

`ci-gate` is the WP0.5 exit check. It already required format, lint, unit tests, integration tests, install-e2e, console e2e, the credential-free live rig, perf-smoke, and the operator journeys. It now also requires a gitleaks scan, a supply-chain scan, and a GitGuardian result. The job still uses `if: always()` and exits non-zero unless every required job succeeded.

The credential-free rig writes `SKIPPED-NO-CREDENTIALS` for `live_enforce`, `live_mcp`, and `live_kill` when the harness has no key. That status is not a pass. `testrig.ModelSkipCountedAsPass` fails the rig when a model check is `pass` and credentials are not `present`. After `make live-rig`, CI runs `go run ./testrig/cmd/assert-skips`, which requires those three checks to be `SKIPPED-NO-CREDENTIALS`.

The gate list, the severity threshold, and the manual gates are in [`docs/release-gates.md`](docs/release-gates.md).

## Component status

One row per WP0.5 component. Status is against `main` at `304c8de`, plus this branch for component 12. The CI link is the `ci` workflow on the merge commit. Package reports cite earlier pull-request runs; those URLs are in the package `BUILD-REPORT.md` files. Known gaps are the ones still true in the code. Where a package report or PR body described a gap that later code closed, the row says so.

| # | Component | Status | PR | Merge SHA | CI on the merge commit | Known gaps |
|---|---|---|---|---|---|---|
| 1 | Monorepo scaffold, CI, report templates | merged | [#1](https://github.com/yansigit/agent-governance/pull/1) | `e96115ac7d8a7d83bc3bd6e69e372f86a42bc2ed` | [47578625150](https://github.com/yansigit/agent-governance/actions/runs/47578625150) success | `go test ./...` at the repo root fails because of `go.work`. The race detector is not in CI. Branch protection returned HTTP 403. The package report says image push only echoes; `.github/workflows/release.yml` on `304c8de` builds and pushes. Run [47872605103](https://github.com/yansigit/agent-governance/actions/runs/47872605103) succeeded. Three earlier `image-push` runs failed with `error from registry: denied`: [47704852788](https://github.com/yansigit/agent-governance/actions/runs/47704852788), [47688855578](https://github.com/yansigit/agent-governance/actions/runs/47688855578), [47757874887](https://github.com/yansigit/agent-governance/actions/runs/47757874887). |
| 2 | Control plane core | merged | [#4](https://github.com/yansigit/agent-governance/pull/4) | `e98a2f9b6b4a7615fec3503b9bead90a7418c9fd` | [47618052131](https://github.com/yansigit/agent-governance/actions/runs/47618052131) success | Propagation time is local push-and-ack, not a laptop round trip. Audit search has no session, command class, or decision columns. Export is JSONL and CSV; there is no SIEM webhook. `X-Tenant-ID` selects the tenant. Retention days are stored and not enforced. The report's "spend, endpoint, console, approvals, kill switch, and persistent channel are not implemented" is closed by later components, except the persistent channel: the kill path is HTTP long-poll (`wait-ms` on `endpoint/agent/cmd/agent`). |
| 3 | Endpoint inventory | merged | [#3](https://github.com/yansigit/agent-governance/pull/3) | `26a7862ea1622d7b44cded460d72fdef30f8270f` | [47581211124](https://github.com/yansigit/agent-governance/actions/runs/47581211124) success | Detection in this package was fixture trees. Tool lists are supplied by the caller. Env, headers, and URL userinfo are omitted; a token in a stdio argument would be reported. Antigravity plugin configs and system managed configs are not scanned. `CLAUDE_CONFIG_DIR`, `XDG_CONFIG_HOME`, and `CODEX_HOME` are not read. |
| 4 | Pre-execution enforcement | merged | [#6](https://github.com/yansigit/agent-governance/pull/6) | `f4b3d0d04dcc23c8f5e2d2f7d5d25551ec95224e` | [47623239771](https://github.com/yansigit/agent-governance/actions/runs/47623239771) success | The classifier is not a shell parser. Codex and Antigravity can still run a tool if the hook process is killed before it prints deny, except where the harness documents fail-closed. The endpoint chain is a file. Holds are files polled every 20ms, not the approvals API. `governance-hook decide` does not check `contracts/rbac`. |
| 5 | Kill switch and redacted event stream | merged | [#8](https://github.com/yansigit/agent-governance/pull/8) | `e8c8d93aa06e72f20f4b6cc4c73aff106cf5fa7f` | [47704852867](https://github.com/yansigit/agent-governance/actions/runs/47704852867) success | The design's channel is a persistent mTLS stream. This path is HTTP long-poll down and HTTP POST up. NATS is not wired. Control-plane kill routes authorize with `X-Tenant-ID` and `X-Actor` only. An agent restart drops the in-memory session table. The package report says the console kill page does not call the API. PR #13 closed that when `CONSOLE_CONTROL_URL` is set. When the URL is empty, the page is still the in-memory catalog. `install-endpoint.sh` does not start `endpoint/agent/cmd/agent`. |
| 6 | Spend tracking and budget caps | merged | [#2](https://github.com/yansigit/agent-governance/pull/2) | `7d7c19e6f54e8aba48e1c35b01564eeee9d580d4` | [47622717274](https://github.com/yansigit/agent-governance/actions/runs/47622717274) success | The ledger is a process-local map (`services/spend/service.go`). There is no PostgreSQL `spend_ledger`. A restart drops it. USD math truncates below one micro-dollar. Unmetered usage cannot trip a USD cap. The HTTP handler does not authenticate. Audit append and the ledger rollback are not one transaction. |
| 7 | MCP allowlist and light model policy | merged | [#5](https://github.com/yansigit/agent-governance/pull/5) | `290c909984ada9d44879d42fea4513af5426bd51` | [47623013683](https://github.com/yansigit/agent-governance/actions/runs/47623013683) success | No per-tool allow inside an allowed server. No task-class routing document. Inventory reports do not contain model ids. `hash_unobserved` is flagged, not blocked. The endpoint hook does not stop a harness from launching an MCP process. Teams are a string on the endpoint. |
| 8 | Console, wired to spend, policy, audit, and kill | merged | [#7](https://github.com/yansigit/agent-governance/pull/7) then [#13](https://github.com/yansigit/agent-governance/pull/13) | `304c8de278d68ddf8ef910793c04aa6072983a7a` (#13). #7 is `0227e14fd7240f3a19fc2489cb6bf3b21f1fed8d` | [#13 push 47872605047](https://github.com/yansigit/agent-governance/actions/runs/47872605047) success. [#13 PR 47858115410](https://github.com/yansigit/agent-governance/actions/runs/47858115410) success, including GitGuardian. #7 push [47623533052](https://github.com/yansigit/agent-governance/actions/runs/47623533052) | PR #13 left unwired: a durable spend ledger, OIDC token exchange (`POST /api/auth/oidc/start` is 501), the in-memory approvals queue (not fed by endpoint file holds), the MCP inventory catalog, and tool-call `Evaluate` (not audited). Sessions live in the console process. `console_accounts` has no row level security. An approval decision is written in memory and then appended to the audit log. Copy-only PR #10 (`6869a1a8b2f717b6955118eb232221f0c7c2bca0`) is not a separate component. |
| 9 | Self-host install and endpoint enrolment | merged | [#9](https://github.com/yansigit/agent-governance/pull/9) | `ccd6bf990838e2f7c58a2687fdfb38b3c059f913` | [47688855441](https://github.com/yansigit/agent-governance/actions/runs/47688855441) success | Helm was rendered and linted, not installed into a cluster. The e2e path is Compose. Redis and NATS start and pass health checks. No Go code in this repo reads them. Compose Postgres and Redis are not TLS. Sign-in is a local password. `install-endpoint.sh` builds `endpoint-agent` and, with `--run`, starts that heartbeat loop. It does not install `governance-hook` and does not start the kill poller. |
| 10 | Live-agent test rig | merged | [#11](https://github.com/yansigit/agent-governance/pull/11) | `6877e88af30e6de75e10739023d3ff214003e584` | [47757874978](https://github.com/yansigit/agent-governance/actions/runs/47757874978) success. Package report's credential-free run: [47756382817](https://github.com/yansigit/agent-governance/actions/runs/47756382817) | No harness API key was available. `live_enforce`, `live_mcp`, and `live_kill` were `SKIPPED-NO-CREDENTIALS` for all five harnesses (`testrig/TEST-REPORT.md`). That status was not a pass. `live_mcp` fails on purpose when credentials exist. A harness that exits before registration is a `sleep` stand-in. A full live run with real keys has not been executed. |
| 11 | Operator journeys and performance | merged | [#12](https://github.com/yansigit/agent-governance/pull/12) | `a41bcbf8a5c5ba5aec79563d363a810674c8b5cc` | [47857085255](https://github.com/yansigit/agent-governance/actions/runs/47857085255) success. PR run [47839324260](https://github.com/yansigit/agent-governance/actions/runs/47839324260) success | Journeys: 10 of 10 passed on the VM in `acceptance/TEST-REPORT.md`. The full fan-out is 50 HTTP receipt posts, not 1,000 concurrent gateway connections. The spend ledger in that process is memory. The journey writes the policy file itself. The manual `perf` workflow had not been dispatched when the package report was written, and it still has not: see below. PR #12 said the console spend page and kill page were unwired. PR #13 wired both when the console URLs are set. |
| 12 | Release gates and this rollup | open | [#14](https://github.com/yansigit/agent-governance/pull/14) | not merged. Evidence commit `bf8d13818c80092fe8e5d4b99b88b2577afa24b7`. | [47875843109](https://github.com/yansigit/agent-governance/actions/runs/47875843109) success: format, lint, unit-tests, integration-tests, install-e2e, e2e, live-rig, perf-smoke, user-journeys, secret-scan, supply-chain, gitguardian, ci-gate. GitGuardian Security Checks also passed. | GitGuardian is required on pull requests. On a push, the app does not create a check (confirmed on `a41bcbf`: the check runs were GitHub Actions only). `secret-scan` still runs. Live model checks, the 1,000-connection scale, the approvals round-trip, the SIEM webhook, the AWS and GCP login gates, branch protection, and dogfood stay manual. Reasons are in `docs/release-gates.md`. |

## Measured performance

Source of the local numbers: `acceptance/TEST-REPORT.md`, section Performance. The report says both commands exited 0. Host printed by `acceptance/perf/run.sh`: Linux 6.12.115+, x86_64, Intel Xeon, MemTotal 16387320 kB, 4 CPUs, PostgreSQL 16.16, API on 127.0.0.1:18080. This rollup does not re-time them.

Full (`bash acceptance/perf/run.sh full`, `endpoints: 50` in `planFor`):

| Section | Measured | Floor in `floors("full")` |
|---|---|---|
| decision p50 / p95 / p99 | 2.247 / 2.937 / 4.461 ms (43211 requests, 0 errors) | 25 / 80 / 150 ms |
| push | 7.274 ms, ack 27.505 ms, 50 of 50 receipts | push ≤ 3000 ms |
| audit | 5063 appends in 3.000618898 s = 1687.32/s, verify ok | ≥ 40/s |
| kill p50 / p95 / p99 | 2.829 / 4.411 / 5.456 ms (20 samples) | p95 ≤ 1000 ms |

Smoke (`bash acceptance/perf/smoke.sh`, 8 endpoints):

| Section | Measured | Floor in `floors("smoke")` |
|---|---|---|
| decision p50 / p95 / p99 | 0.487 / 0.718 / 0.97 ms (7837 requests, 0 errors) | 500 / 800 / 1000 ms |
| push | 2.903 ms, ack 7.408 ms, 8 of 8 receipts | push ≤ 5000 ms |
| audit | 1675 appends in 1.000121945 s = 1674.80/s, verify ok | ≥ 5/s |
| kill p95 | 4.013 ms (1 sample) | ≤ 3000 ms |

GitHub-hosted runners: `gh run list` for workflow `perf.yml` returned `total_count` 0. `gh workflow run perf.yml --ref main -f mode=full` returned HTTP 403, `Resource not accessible by integration`. There are no GitHub-hosted numbers to put beside the local ones.

## Supply-chain measurements on this machine

Toolchain for the Go scans: `go1.27.4 linux/amd64`. Scanners: gitleaks 8.30.1, syft 1.57.2, grype 0.122.1, govulncheck v1.10.0.

Before `.gitleaks.toml`, `gitleaks detect` on 55 commits reported 2 findings, both fixtures: rule `curl-auth-header` in `endpoint/agent/enforce/class_test.go` line 55, and rule `generic-api-key` in `contracts/redact/redact_test.go` line 59. With the allowlist, the same command reported `no leaks found`.

Before the dependency bump, `grype --fail-on high` on the Syft SBOM exited 2. The high and critical rows were `golang.org/x/crypto` v0.46.0 (critical GHSA-5cgq-3rg8-m6cv, GHSA-f5wc-c3c7-36mc, GHSA-vgwf-h737-ff37, GHSA-x527-x647-q7gg, GHSA-rm3j-f69w-wqmq, GHSA-89gr-r52h-f8rx, GHSA-jppx-rxg9-jmrx; high GO-2026-6355, GHSA-q4h4-gmj2-qvw2, GHSA-w879-237q-wc7r, GO-2026-6303, GO-2026-6354) and `github.com/klauspost/compress` v1.20.1 (high GO-2026-6865). After `console` moved to `golang.org/x/crypto` v0.60.0 and the modules that select compress moved to v1.20.5, the same command printed `No vulnerabilities found` and exited 0.

`govulncheck` v1.1.4 panics on this toolchain (`unexpected expr: *ast.KeyValueExpr` in `golang.org/x/tools` v0.29.0). The pinned scanner is v1.10.0. It printed `No vulnerabilities found` in all 20 modules, with `GOWORK=off`.

`npm audit --audit-level=high` printed `found 0 vulnerabilities` in `console/e2e` and in `acceptance/console`.

## Commands

Working directory: repository root. `go1.27.4 linux/amd64`.

```sh
go test -count=1 -run 'TestCIWorkflow|TestReleaseGatesDocument|TestSkippedModelCheckIsNotAPass|TestCredentialFreeModelChecksRejectsMissingResults' ./testrig
gitleaks detect --source . --redact --config .gitleaks.toml --exit-code 1
bash scripts/supply-chain.sh
```

`go test` of those packages exited 0. gitleaks exited 0 after the allowlist. The supply-chain script's pieces were run as separate commands (syft, grype, govulncheck per module, both npm audits) and each exited 0 after the dependency bump. `make test` for the whole workspace was not re-run locally for this report.

GitHub Actions run [47875843109](https://github.com/yansigit/agent-governance/actions/runs/47875843109) on pull request #14, event `pull_request`, head `bf8d13818c80092fe8e5d4b99b88b2577afa24b7`, concluded success. Every job succeeded: `format`, `lint`, `unit-tests`, `integration-tests`, `install-e2e`, `e2e`, `live-rig`, `perf-smoke`, `user-journeys`, `secret-scan`, `supply-chain`, `gitguardian`, and `ci-gate`. GitGuardian Security Checks on the same commit passed: https://github.com/yansigit/agent-governance/runs/146827205641. The commit that records this URL is a docs follow-up and does not, by itself, re-prove those jobs.

## Honest gap list

Verified against the tree at `304c8de` plus the commits on this branch. Each item is still true.

1. Live-rig model checks are `SKIPPED-NO-CREDENTIALS` until harness keys exist. `testrig/run.go` skips `live_enforce`, `live_mcp`, and `live_kill` when the harness has no credential. `testrig/TEST-REPORT.md` records that status for `claude-code`, `opencode`, `codex`, `grok`, and `agy`. No full live run with real keys has been executed (`testrig/BUILD-REPORT.md`). The new gate treats that status as not a pass.
2. Performance fan-out is 50 endpoints in `planFor("full")`, and 8 in smoke. `docs/design-agent-governance-product.md` §5 names 1,000+ concurrent connections. The generator posts HTTP receipts. It does not open those connections. WP4's 10k is also unmet. The local full and smoke numbers are the tables above, from `acceptance/TEST-REPORT.md`.
3. The spend ledger now persists in PostgreSQL (`spend_budgets`, `spend_ledger`, `spend_periods`, `spend_high_water`, `spend_holds`, `spend_overrides`) when mounted on the control plane. Remaining gap: each operation loads the tenant snapshot into memory and writes a diff; summation and rollups are not SQL aggregates, and `New`/`cmd/spend` still use the in-memory fallback.
4. `deploy/install-endpoint.sh` does not install `governance-hook` and does not start the kill poller. It builds `endpoint/agent/cmd/endpoint-agent`. `--run` starts `endpoint-agent run`, the heartbeat loop. The kill poller is `endpoint/agent/cmd/agent`.
5. OIDC token exchange is unimplemented. `console/http.go` answers `POST /api/auth/oidc/start` with 501 and `oidc token exchange is not implemented`. The approvals queue is the in-memory `catalog` map. Endpoint holds are files polled by the hook (`endpoint/agent/enforce/BUILD-REPORT.md`). The queue is not fed by those files. PR #13 states the same leftovers.
6. The full `perf` workflow has not run on GitHub-hosted runners. Workflow `perf.yml` has zero runs. Dispatch from this environment returned HTTP 403.

Also still true, from the package reports, and checked where the code is named above:

- Redis and NATS are started by Compose. No Go file imports a Redis or NATS client.
- The kill path is HTTP long-poll, not the design's persistent mTLS stream, and NATS is unwired.
- There is no SIEM webhook. Export is JSONL and CSV (`services/BUILD-REPORT.md`).
- `go test ./...` at the repository root fails because of `go.work`. The race detector is not in CI.
- Branch protection could not be set. The scaffold report recorded HTTP 403 on the protection API and on rulesets.
- Helm has not been installed into a cluster. The install e2e path is Docker Compose.
- `live_mcp` is specified to fail when credentials are present, because a policy decision is not an observed launch refusal.

Closed since the package reports, so they are not open gaps:

- PR #13 wires the console to the spend ledger, the policy document, audit decisions, and the control-plane kill API when `CONSOLE_CONTROL_URL` and `CONSOLE_SPEND_URL` are set. PR #8 and PR #12 described an in-memory console kill that did not call the API. That remains only when `CONSOLE_CONTROL_URL` is empty.
- Image push is no longer an echo. `release.yml` builds and pushes. The `304c8de` release run succeeded. The component 1 appendix below still says the jobs only echo; that sentence is the 2026-12-05 package report.

## Out of scope

Building the durable spend store, OIDC, the approvals feed, the 1,000-connection load, or a live model run. Those are the gaps above. This component records them and fails CI when an automated gate regresses.

## Appendix: component 1 package report

The scaffold has no package directory. Its report occupied this file until component 12. The text below is that report, unchanged. `TEST-REPORT.md` at the repository root is still the scaffold test report.


# BUILD-REPORT

Package: repository root (monorepo scaffold)
Component: WP0.5 component 1 of 12 — monorepo scaffold, CI, and report templates
Date: 2026-12-05
Commit: branch `wp05-scaffold` (this file is added with the scaffold; hashes are in the pull request)

## What was built

A monorepo skeleton for `yansigit/agent-governance`. Later packages have sibling directories, CI runs format, lint, and unit tests on pull requests and on `main`, and report templates say where filled reports go.

Layout, and why this one:

The product is not one library. It is a Go endpoint binary, several Go control-plane services, a web console, a Helm/Terragrunt install, and a harness test rig. Those are siblings at the repo root (`services/`, `endpoint/`, `console/`, `deploy/`, `testrig/`) so a later component fills an existing directory. `contracts/harness` and `contracts/rbac` hold the shared ids (five harness families, four console roles) so later packages do not invent a second list. Go modules are linked by `go.work` (Go 1.27). There is no root library module.

The harness list follows the product correction, not the older enum in the design's data-model sketch: `claude-code`, `opencode`, `codex`, `grok` (alias `cursor`), `agy`. Gemini CLI is not a family. Console roles are `admin`, `approver`, `viewer`, `auditor`.

No control-plane handlers, endpoint behavior, console UI, Helm chart, or Terragrunt module was added. `services/*` and `endpoint/agent` export a stable `Name` only. `deploy/helm` has no `Chart.yaml` on purpose: an empty chart would look installable.

## Commands

Working directory: repository root. Toolchain: `go1.27.4 linux/amd64`, golangci-lint `v2.15.0`.

```sh
make fmt-check
make lint
make test
make ci
go test -race -count=1 ./...   # inside each module; not part of make ci
go test ./...                  # at the repo root; this fails, see Honest negatives
```

`make test` and `make lint` loop `go list -m` and run inside each module. CI's unit-test job runs `make test`. CI's lint job installs golangci-lint v2.15.0 and runs `make lint`.

## Test results

`make ci` exited 0. `gofmt` printed nothing. Each module reported `0 issues` from golangci-lint and `ok` from `go test`:

- `contracts/harness`
- `contracts/rbac`
- `endpoint/agent`
- `services/api`
- `services/audit`
- `services/gateway`
- `services/policy`
- `testrig`

`go test -race -count=1 ./...` in each module also exited 0. The race detector is not part of the CI job.

Detail, including the failures from the first test run and what was not tested: `TEST-REPORT.md`.

## Evidence

- Workflow files: `.github/workflows/ci.yml`, `.github/workflows/release.yml`
- `testrig/workflow_test.go` asserts `ci` triggers on `pull_request` and on `push` to `main`, and that `release` triggers only on `push` (branch `main` and tags `v*.*.*`) with jobs `image-push` and `tag-bump`
- Both workflows set `permissions: contents: read`. Release job steps do not check out the repo and do not run a publish or tag command
- `contracts/harness/harness_test.go`, `contracts/rbac/rbac_test.go`
- Local `make ci` exit 0, as above
- GitHub Actions run `47565926820` on pull request #1, event `pull_request`, head `74ed6b22b8287a27940ac1e22eb111405d7a7222`: conclusion `success`. Jobs `format`, `lint`, `unit-tests`, and `ci-gate` all succeeded. https://github.com/yansigit/agent-governance/actions/runs/47565926820
- The only workflow in that run list for `wp05-scaffold` is `ci`. `release` did not run on the pull request

## Honest negatives

- `go test ./...` at the repository root fails: `pattern ./...: directory prefix . does not contain modules listed in go.work or their selected dependencies`. The same happens for `./services/...`, because that directory is a parent of several modules. Use `make test`.
- Image push and tag bump do not publish anything. The jobs exist so they are wired to `main` and absent from pull requests. They echo a message and exit 0. A push to `main` will run those jobs and still push no image and create no tag.
- This run could not read or set branch protection (`gh api repos/yansigit/agent-governance/branches/main/protection` returned HTTP 403, "Resource not accessible by integration"). Rulesets returned HTTP 403, "Upgrade to GitHub Pro or make this repository public". `ci-gate` fails the check when format, lint, or unit tests fail. Whether GitHub blocks the merge button depends on a required-check setting this token could not confirm or change.
- The race detector passed locally and is not in CI.
- The Actions run above is for commit `74ed6b2`, which is the parent of the commit that records this URL. A docs-only follow-up does not re-prove the Go tests by itself; CI on that follow-up is a separate run.

## Out of scope

Endpoint inventory and hooks, control-plane APIs, policy evaluation, audit log, console UI, Helm chart, Terragrunt modules, harness runners, image build, and registry publish. Those are later components. Gemini CLI was not scaffolded.

## WP3 — OpenTelemetry

Date: 2026-12-07. Branch `wp3-otel`, commits `84921f5`, `e040bb0`, `d76af0c`. The measurements are in `observability/BUILD-REPORT.md` and `observability/TEST-REPORT.md`.

The control-plane API, policy engine, enforcement decisions, spend handler, kill-switch path, endpoint agent, and console export traces, metrics, and logs through `observability`. Trace context is W3C `traceparent` from the console client to the API and then to the endpoint. Compose and Helm add collector `0.166.0`, Tempo `2.10.10`, Prometheus `v3.16.0`, Loki `3.6.23`, and Grafana `13.2.7` with one dashboard. Grafana has no committed password.

On this machine, perf smoke with the SDK on passed (`decision p50_ms=0.83`, `p95_ms=1.268`, `p99_ms=1.599`, `push_ms=3.657`, `audit per_sec=1342.96`, `kill p95_ms=5.387`). The same smoke with `OTEL_SDK_DISABLED=true` also passed. In-process overhead was `n=4000 noop_ns=5921 sdk_ns=6514 overhead_ns=593`. A local collector stored Tempo trace `2cf14b57ba11b70db775960a82ffc830` and a Loki line `kill engaged` that did not contain the prompt fixture. Grafana itself was not started. Datadog was not run.
