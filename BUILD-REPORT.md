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
