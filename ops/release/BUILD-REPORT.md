# BUILD-REPORT

Package: `ops/release` and `.github/workflows/ci.yml`
Component: WP6 6a pipeline standards and release ledger
Date: 2026-12-08
Commit: implementation `2c4d1a45e6514bd3d179b6694bd0b4b18cdd1c6a`. The ledger commit that adds this file points at that SHA and is the pull request head.

## What was built

Pipeline standard version 1 in `docs/pipeline-standard.md`. It names each gate, what the gate blocks, how a waiver is recorded (a row in `docs/pipeline-waivers.md`, never a silent skip), and how the standard version is bumped.

`.github/workflows/ci.yml` has one job per gate. This package recorded `pipeline-standard-version: 1`. `ci-gate` fails unless every required job succeeded. No gate sets `continue-on-error`. The CloudFormation package later sets the marker to 2 because `iac` also scans that template.

The first CI run of this package, `47963959274` on `b9d07b29b6b966a090844439c87725c319c81eaa`, recorded 184 check runs. Each of the 13 caller jobs invoked one reusable workflow that declared all 14 jobs, so GitHub stored a check run for every skipped job. The selected gate still ran once. That reusable workflow was removed so later pulls do not repeat the extra check runs.

`ops/release` appends a release record (version, commit range, gate results) and rewrites `CHANGELOG.md` from the ledger. The first record is version `6a.0`, commits `ef88755afb742b6a341af8ee9ce7506d0cd9781d`..`2c4d1a45e6514bd3d179b6694bd0b4b18cdd1c6a`, recorded `2026-12-08T01:17:08Z`.

`.github/workflows/release-ledger.yml` prints the ledger on a push to `main`. It does not commit.

## Commands

Working directory: `/agent/repos/agent-governance`. Go `go1.27.4 linux/amd64`.

```sh
make fmt-check
make test
make lint
go run ./ops/release/cmd/ledger -ledger ops/release/ledger.json -changelog ops/release/CHANGELOG.md -gates ops/release/evidence/6a-gates.json -version 6a.0 -from ef88755afb742b6a341af8ee9ce7506d0cd9781d -to 2c4d1a45e6514bd3d179b6694bd0b4b18cdd1c6a
```

`make fmt-check`, `make test`, and `make lint` exited 0 before the implementation commit. golangci-lint 2.15.0 reported 0 issues.

## Test results

`go test ./ops/release/` and `go test ./testrig/` passed. `TestCommittedLedgerMatchesChangelog` checks the changelog text equals `Changelog(records)` for the committed ledger.

## Evidence

- `docs/pipeline-standard.md`
- `docs/pipeline-waivers.md` (no rows)
- `ops/release/ledger.json`
- `ops/release/CHANGELOG.md`
- `ops/release/evidence/6a-gates.json`

## Honest negatives

- Integration, install, e2e, live-rig, perf-smoke, user journeys, secret-scan, supply-chain, GitGuardian, and iac are `not-run` on this record. They were not executed locally. CI on the pull request is the run that produces those results, and this ledger row does not claim them.
- The push workflow does not append a row. A bot commit would hide the review of gate results, and the workflow token is read-only.
- The datastore scale release (`6f.0`) is a different pull request. It is not in this ledger.

## Out of scope

Progressive delivery, DORA, ephemeral environments, CloudFormation, the runbooks, and the Postgres lab.
