# TEST-REPORT

Package: `ops/release`
Component: WP6 6a pipeline standards and release ledger
Date: 2026-12-08
Commit: implementation `2c4d1a45e6514bd3d179b6694bd0b4b18cdd1c6a`

## Commands and results

Working directory: `/agent/repos/agent-governance`. Go `go1.27.4 linux/amd64`.

| Command | Result |
|---|---|
| `make fmt-check` | exit 0 |
| `make test` | exit 0, every module |
| `make lint` | exit 0, golangci-lint 2.15.0, 0 issues in every module |
| `go test -count=1 ./ops/release/` | pass, including `TestCommittedLedgerMatchesChangelog` |
| `go test -count=1 ./testrig/` | pass, including `TestCIJobsCallTheReusableGate`, `TestPipelineStandardVersion`, `TestReusableGatesDoNotContinueOnError`, and `TestCIWorkflow` |

## Ledger record 6a.0

Recorded `2026-12-08T01:17:08Z`. Range `ef88755afb742b6a341af8ee9ce7506d0cd9781d`..`2c4d1a45e6514bd3d179b6694bd0b4b18cdd1c6a`.

Success: format, lint, unit-tests.

Not run, with a reason in `ops/release/evidence/6a-gates.json`: integration-tests, install-e2e, e2e, live-rig, perf-smoke, user-journeys, secret-scan, supply-chain, gitguardian, iac.

## Not run

The ten gates listed above. Not run locally. No result is recorded as a success for them.
