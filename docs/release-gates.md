# WP0.5 release gates

Component 12. `ci-gate` in `.github/workflows/ci.yml` is the single automated gate. It runs with `if: always()` and exits non-zero unless every job below succeeded. A regression in any of them fails the build.

The product design's MVP claim is in `docs/design-agent-governance-product.md` §4.1: see the agents, stop the dangerous action before it runs, cap spend, and prove what happened. The unified build's credential rule is in `docs/design-unified-product-build.md`: the builder does not hold the user's cloud or harness credentials.

## Automated

| Gate | Job | What fails the build |
|---|---|---|
| Format, lint, and unit tests for every module | `format`, `lint`, `unit-tests` | `make fmt-check`, `make lint`, or `make test` exits non-zero |
| Integration tests | `integration-tests` | `make integration` against Postgres 16 exits non-zero |
| Console browser tests | `e2e` | `make e2e` exits non-zero |
| Install from scratch and enrol an endpoint | `install-e2e` | `bash deploy/e2e/install_and_enrol.sh` exits non-zero |
| Operator journeys | `user-journeys` | `bash acceptance/journeys/operator.sh` exits non-zero |
| Performance smoke inside its ceilings | `perf-smoke` | `bash acceptance/perf/smoke.sh` exits non-zero. Smoke ceilings are in `floors("smoke")`: decision p50/p95/p99 500/800/1000 ms, push 5000 ms, audit at least 5/s, kill p95 3000 ms |
| Credential-free live rig | `live-rig` | `make live-rig` exits non-zero, or `go run ./testrig/cmd/assert-skips` finds a model check that is not `SKIPPED-NO-CREDENTIALS`. A skipped model check is not a pass. A pass while credentials are absent fails the rig |
| No hardcoded secrets | `secret-scan` | gitleaks 8.30.1 reports a finding in the tree or git history. `.gitleaks.toml` allowlists only the synthetic fixtures in `contracts/redact/redact_test.go` and `endpoint/agent/enforce/class_test.go` |
| GitGuardian clean | `gitguardian` | On a pull request, the `GitGuardian Security Checks` check run is missing or is not `success`. On a push, a reported check that is not `success` fails the job. The app does not create that check on pushes to `main`; absence on a push is not a failure, and `secret-scan` still runs |
| Supply chain | `supply-chain` | See the severity threshold below |
| Terragrunt install checks | `iac` | `bash deploy/terragrunt/scripts/install.sh` exits non-zero. The script runs `terragrunt hcl format --check`, `tofu fmt`, `tofu validate`, `tofu test`, `tflint`, and `trivy config`. It does not apply and it does not plan against AWS |

## Severity threshold

The supply-chain job fails when any of these is true:

- Grype 0.122.1, reading the Syft 1.57.2 SPDX SBOM, reports a vulnerability of severity **high** or **critical** (`grype --fail-on high`).
- govulncheck v1.10.0 (`golang.org/x/vuln`) reports a **reachable** vulnerability in any module (`GOWORK=off govulncheck ./...` exits non-zero).
- `npm audit --audit-level=high` in `console/e2e` or `acceptance/console` reports a **high** or **critical** advisory.

Moderate, low, and negligible findings are printed and do not fail the job. Unknown severity does not fail the Grype threshold. There is no exception list.

The `iac` job fails when Trivy 0.77.0 `trivy config` reports a Terraform misconfiguration of severity **HIGH** or **CRITICAL** (`--severity HIGH,CRITICAL --exit-code 1`). The same command and threshold scan `deploy/cloudformation/control-plane.yaml`. LOW and MEDIUM findings are printed and do not fail the job. Unknown severity does not fail this threshold. There is no exception list. `tofu test` plans each module with `mock_provider "aws"`. A live `terragrunt run --all plan` is not part of the job, because it reads the S3 backend. The Terragrunt step sets `GITHUB_TOKEN` so `tflint --init` does not call the GitHub API anonymously.

## Manual

These are named by the design and are not a green CI check. The reason is why they are not automated.

| Gate | Reason |
|---|---|
| Live model checks (`live_enforce`, `live_mcp`, `live_kill`) | Harness API keys are not available to CI. The unified build forbids putting user credentials on the builder. `make live-full` is the manual command. Without keys the three checks are `SKIPPED-NO-CREDENTIALS`, and that status is not a pass. `live_mcp` is specified to fail when keys are present, because the hook does not stop an MCP process from launching. |
| 1,000+ concurrent gateway connections, and WP4's 10k | `docs/design-agent-governance-product.md` §5 cites that scale. `acceptance/perf` posts HTTP receipts. Full mode uses 50 endpoints. Smoke mode uses 8. Neither opens a persistent gateway connection. `perf-smoke` is the automated ceiling check. The full run is `.github/workflows/perf.yml`, which is `workflow_dispatch` only. |
| Approval hold from the endpoint into the console queue | §4.1 says a hold pauses the agent and an approver decides in the console. Endpoint holds are files polled by `governance-hook`. The console queue is the in-memory catalog and is not fed by those files. No current test can pass that path. |
| SIEM webhook export | §4.1 includes a SIEM-friendly webhook. Export is JSONL and CSV. `services/BUILD-REPORT.md` records that there is no webhook. The check does not exist. |
| AWS live apply and the GCP project | `docs/design-unified-product-build.md` stops at the user's AWS login (WP1b) and GCP billing (WP4). WP1a automates the offline Terragrunt checks in the `iac` job. Apply, a live plan, the state bucket, and the EKS cluster still wait for an AWS login. The builder does not hold the credentials. |
| Branch protection that requires `ci-gate` | The workflow fails the check. GitHub blocks the merge button only when an admin requires it. The scaffold report recorded HTTP 403 from the branch-protection and rulesets APIs. |
| Dogfood | §11's claimable line waits on a person using the installed product. CI does not do that. |

## GitLab CI

`.gitlab-ci.yml` is the same gate on GitLab. `ci-gate` there runs `deploy/gitlab/ci-gate.sh`, which exits non-zero unless the same jobs succeeded. The command each job runs, the Postgres 16 service, and the Compose Redis and NATS images are mapped in `deploy/gitlab/PARITY-REPORT.md`. GitHub Actions is what this repository executes. The GitLab pipeline runs after the mirror in `deploy/gitlab/MIRROR-RUNBOOK.md`. That push is not part of the WP1d build.
