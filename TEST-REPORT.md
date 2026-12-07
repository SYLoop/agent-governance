# TEST-REPORT

Package: repository root (monorepo scaffold)
Component: WP0.5 component 1 of 12 — monorepo scaffold, CI, and report templates
Date: 2026-12-05
Commit: branch `wp05-scaffold`

## Scope

Tests for the scaffold itself: harness and role vocabulary, reserved module ids, repo layout, report-template headings, and CI workflow policy. No product behavior is under test because none is implemented.

## Commands

Repository root. `go version go1.27.4 linux/amd64`. golangci-lint `2.15.0`.

```sh
make ci
```

`make ci` is `make fmt-check`, then `make lint`, then `make test`. Lint and test run inside each `go.work` module.

Separate local command, not in CI:

```sh
# inside each module from `go list -m -f '{{.Dir}}'`
go test -race -count=1 ./...
```

Root command, expected to fail:

```sh
go test ./...
```

## Unit tests

`make test` after `go clean -testcache`: every module `ok`, `make ci` exit 0.

| Module | Tests |
|---|---|
| `contracts/harness` | `TestAllFamilies`, `TestIDsAndAliasesDoNotCollide`, `TestLookup` (ids, `cursor` → `grok`, rejects `gemini-cli`, `gemini`, mixed case, empty) |
| `contracts/rbac` | `TestAllRoles` (`admin`, `approver`, `viewer`, `auditor`), `TestParse` (accepts those four, rejects `Admin`, `owner`, `editor`, `superuser`, empty) |
| `services/api`, `services/gateway`, `services/policy`, `services/audit`, `endpoint/agent` | `TestName` checks the reserved id (`api`, `gateway`, `policy`, `audit`, `endpoint-agent`) |
| `testrig` | `TestLayout`, `TestGoWorkUsesModules`, `TestModulePaths`, `TestReportTemplates`, `TestReportPlacementNote`, `TestCIWorkflow`, `TestReleaseWorkflowIsMainOnly` |

`gofmt -l` was empty. golangci-lint v2.15.0 (`default: standard`) reported `0 issues` in each module. `golangci-lint config verify` exited 0.

`go test -race -count=1 ./...` in each module exited 0 (about 1.0s test time per module, 17s wall clock for the loop).

## Integration tests

No test against a running control plane or endpoint. The on-disk workflow tests do not execute Actions.

GitHub Actions did execute `.github/workflows/ci.yml` on pull request #1. Run `47565926820` (event `pull_request`, head `74ed6b22b8287a27940ac1e22eb111405d7a7222`) concluded `success`: `format` 7s, `lint` 31s, `unit-tests` 30s, `ci-gate` 4s. https://github.com/yansigit/agent-governance/actions/runs/47565926820 The `release` workflow was not triggered. This is CI for the scaffold, not an integration test of the product.

## End-to-end tests

None. There is no endpoint, control plane, console, or install to walk.

## Live tests

None. No cloud account, registry, cluster, or harness binary was called. The release workflow is not executed by the unit tests.

## User-perspective tests

A developer opening this repo can read `README.md` for the directory map, harness families, and roles, then run `make test` from the root. That command succeeded. They cannot enrol a machine, open a console, or install a chart: those directories are reserved and say so in their READMEs.

Checked by reading, not by a browser: `console/README.md` names the four roles and points at `contracts/rbac`. `deploy/helm/README.md` says there is no chart yet.

## Performance

No performance claim. Scaffold tests are sub-second per module without the race detector. `make ci` wall clock on this machine was 2.3s after a warm lint cache (the earlier cold lint of all modules was about 8s). That number is a laptop-side timing of an empty service tree, not a product latency.

## Failures and negatives

These failed on purpose or by mistake before the final run. They are not still failing.

- First `go test` in `contracts/harness`, `contracts/rbac`, each service, and `endpoint/agent` did not compile: `All`, `Lookup`, `Family`, `Role`, and `Name` were undefined. That was the test written before the implementation.
- First `testrig` run failed with missing `go.work`, then, after the root lookup was fixed to use `.git`, with missing README, Makefile, workflows, templates, `console/`, and `deploy/`.
- After `Family` existed, `contracts/harness` failed to compile again: `got != (harness.Family{})` is illegal because the struct contains a `[]string`. The test was changed to `reflect.DeepEqual`. The final run passes.
- `go test ./...` at the repo root still fails with `directory prefix . does not contain modules listed in go.work or their selected dependencies`. `make test` is the command that works. CI calls `make test`, not a root `./...`.
- Race detector is local only. CI does not pass `-race`.
- No integration, end-to-end, or live product test ran. GitHub Actions did run the scaffold workflow: run `47565926820` on pull request #1 (`pull_request`, head `74ed6b22b8287a27940ac1e22eb111405d7a7222`) concluded `success` for `format`, `lint`, `unit-tests`, and `ci-gate`. https://github.com/yansigit/agent-governance/actions/runs/47565926820 `release` was not in the run list for the branch. That Actions run is CI for the workflow files, not a live control plane.
- Branch protection could not be read (HTTP 403). A red `ci-gate` check is not, by itself, proof that the merge button is blocked. See `BUILD-REPORT.md`.

## Evidence

Final local `make test` lines (cache cleared as part of `make ci`):

```text
ok  	github.com/yansigit/agent-governance/contracts/harness	0.002s
ok  	github.com/yansigit/agent-governance/contracts/rbac	0.002s
ok  	github.com/yansigit/agent-governance/endpoint/agent	0.002s
ok  	github.com/yansigit/agent-governance/services/api	0.002s
ok  	github.com/yansigit/agent-governance/services/audit	0.002s
ok  	github.com/yansigit/agent-governance/services/gateway	0.002s
ok  	github.com/yansigit/agent-governance/services/policy	0.002s
ok  	github.com/yansigit/agent-governance/testrig	0.002s
```

Root `go test ./...` (still failing, not used by CI):

```text
pattern ./...: directory prefix . does not contain modules listed in go.work or their selected dependencies
FAIL	./... [setup failed]
FAIL
```

## WP3 — OpenTelemetry

Date: 2026-12-07. The full write-up is `observability/TEST-REPORT.md`.

`make fmt-check`, `make lint` (0 issues per module), and `make test` exited 0 on `wp3-otel` at `d76af0c`. `TestTraceSpansConsoleAPIEndpoint` ran inside the console module test. `TestSpanDropsSecretsPromptsAndToolPayloads` and `TestLogDropsSecretsAndPayloads` assert redaction. Perf smoke passed with the SDK on and with `OTEL_SDK_DISABLED=true`. Both stayed inside the smoke ceilings. Numbers are quoted in the package report. `make integration`, the browser e2e, the live rig, and the operator journeys were not re-run locally for this package. Grafana was not started.
