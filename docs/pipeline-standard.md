# Pipeline standard

pipeline-standard-version: 2

Version 2. Version 1 is the same gate list, with each gate as one job. Version 2 makes `iac` fail when Trivy 0.77.0 reports a HIGH or CRITICAL misconfiguration in `deploy/cloudformation/control-plane.yaml`. A change to what a gate blocks, or to how a waiver is recorded, bumps this number here and the matching line in `.github/workflows/ci.yml`. `testrig.TestPipelineStandardVersion` fails when they differ.

## Gates

Each gate is one job in `.github/workflows/ci.yml`. `ci-gate` fails unless every gate below is `success`. A skipped gate is not a success.

Calling one reusable workflow that contains every gate, once per gate, makes GitHub record a check run for each skipped job as well as the job that ran. Run `47963959274` on `b9d07b29b6b966a090844439c87725c319c81eaa` recorded 184 check runs that way. The gates themselves ran once. Version 1 does not use that shape.

| Gate | Blocks | Command |
|---|---|---|
| format | A merge whose Go files are not `gofmt`-clean | `make fmt-check` |
| lint | A merge that fails golangci-lint 2.15.0 | `make lint` |
| unit-tests | A failing `go test` in any module | `make test` |
| integration-tests | A failing Postgres 16 integration test | `make integration` |
| install-e2e | An install that cannot enrol an endpoint | `bash deploy/e2e/install_and_enrol.sh` |
| e2e | A failing console browser test | `make e2e` |
| live-rig | A live-rig failure, or a model check that is not `SKIPPED-NO-CREDENTIALS` when credentials are absent | `make live-rig` and `go run ./testrig/cmd/assert-skips` |
| perf-smoke | A performance smoke run outside its ceilings | `bash acceptance/perf/smoke.sh` |
| user-journeys | A failing operator journey | `bash acceptance/journeys/operator.sh` |
| secret-scan | A gitleaks finding in the tree or history | `bash scripts/secret-scan.sh` |
| supply-chain | A high or critical vulnerability, a reachable Go vulnerability, or a high npm advisory | `bash scripts/supply-chain.sh` |
| gitguardian | A missing or unsuccessful GitGuardian check on a pull request | `bash scripts/require-gitguardian.sh` |
| iac | A failing offline Terragrunt check, or a HIGH or CRITICAL Trivy finding in the CloudFormation template | `bash deploy/terragrunt/scripts/install.sh` and `bash deploy/cloudformation/trivy-config.sh` |

What each gate blocks, and what is manual rather than a CI job, is also listed in `docs/release-gates.md`. This standard does not weaken that list.

## Waivers

A gate is waived only by a row in `docs/pipeline-waivers.md` on the branch that needs it. The row names the gate, the expiry date, the reason, and the approver. There is no `continue-on-error`, no skipped required job, and no waiver that lives only in a workflow `if`. `testrig.TestCIGatesDoNotContinueOnError` fails if `ci.yml` sets `continue-on-error:`.

An expired waiver does not waive anything. Deleting the row is how a waiver ends.

## Release ledger

Every merge to `main` gets a release record: version, commit range, and the result of each gate. Results are `success`, `failure`, or `not-run`. `not-run` is written down with a reason. It is not recorded as a success.

The command is `go run ./ops/release/cmd/ledger`. Gate results are read from a JSON file. The command appends `ops/release/ledger.json` and rewrites `ops/release/CHANGELOG.md` from that file. The changelog is not edited by hand.

`.github/workflows/release-ledger.yml` runs on a push to `main` and prints the ledger. It does not commit. The workflow token is read-only, and a bot commit would hide the review of the gate results. The person who merges runs the ledger command for that range and commits the row.

## Versioning

This document's `pipeline-standard-version` is the version of the standard. Release versions in the ledger are product releases (`6a.0`, `6f.0`), not standard versions. Bumping the standard version does not by itself create a release record.
