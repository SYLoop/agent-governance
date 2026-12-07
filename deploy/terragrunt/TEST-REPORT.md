# TEST-REPORT

Package: deploy/terragrunt
Component: WP1a — Terragrunt/OpenTofu install for the control plane and its AWS dependencies
Date: 2026-12-07
Commands below ran on the working tree of branch `wp1a-terragrunt` before this report was committed. Layout `2f9af4c28902313558d1d034f5a6dfd2e57c85a8`. Offline checks and the `iac` job `09a4dbfb92243bf0a118cb76d8ad9119f60ed23f`. Base: `4583b759ddb23678df1a8f69363a9f27d069ca5d`. No AWS credentials were set. `AWS_EC2_METADATA_DISABLED=true`.

## Scope

Offline validation of the Terragrunt live units and OpenTofu modules, the Helm interface those values target, the CI job that runs the same script, and a gitleaks scan of the tree. This report does not cover a live AWS plan or apply.

## Commands

Working directory for the IaC script: `/agent/repos/agent-governance/deploy/terragrunt`. Toolchain: OpenTofu v1.13.11, Terragrunt v1.2.4, TFLint v0.66.0, tflint-ruleset-aws v0.50.0, Trivy v0.77.0, Helm v3.16.4+g7877b45. Lock files: hashicorp/aws v6.75.0, hashicorp/random v3.9.1.

```sh
bash scripts/check.sh
```

Exit code: 0. Log time: 2026-12-07T20:55:42Z through the Trivy and Helm sections.

From the repository root, Go 1.27.4 and gitleaks 8.30.1:

```sh
go test ./testrig/ -count=1 -run 'TestCIWorkflow|TestReleaseGatesDocument'
gitleaks detect --source . --redact --config .gitleaks.toml --exit-code 1
```

## Unit tests

`tofu test` plans each module with `mock_provider "aws"` (`command = plan`). Counts from the final `check.sh` log:

| Module | Result |
|---|---|
| control-plane | 2 passed, 0 failed (`not_ready`, `rejects_a_dsn`) |
| eks | 2 passed, 0 failed (`stub`, `rejects_enabled`) |
| elasticache-redis | 2 passed, 0 failed (`encrypted`, `multi_az`) |
| iam | 2 passed, 0 failed (`no_roles_without_oidc`, `roles_are_scoped`) |
| kms | 1 passed, 0 failed (`rotation`) |
| messaging | 2 passed, 0 failed (`names_without_resources`, `rejects_enabled`) |
| network | 2 passed, 0 failed (`private_without_nat`, `nat_is_optional`) |
| rds-postgres | 1 passed, 0 failed (`private_encrypted`) |
| security-groups | 3 passed, 0 failed (`closed`, `rejects_world_cidr`, `allows_a_narrow_cidr`) |
| state-backend | 2 passed, 0 failed (`locked_and_encrypted`, `rejects_account_id_in_bucket`) |

Total: 19 passed, 0 failed. Each module also printed `Success! The configuration is valid.` after `tofu validate`.

`go test` printed `ok github.com/yansigit/agent-governance/testrig 0.004s`. That test requires the `iac` job, `ci-gate` to need it, and the check script to contain `terragrunt hcl format --check`, `tofu test`, `tflint`, `--severity HIGH,CRITICAL`, and `mock_provider`.

## Integration tests

None. The modules are not applied, and they are not composed against a real AWS account. `tofu test` does not call the AWS API.

## End-to-end tests

`check.sh` is the packaged path. It also ran:

- `terragrunt hcl format --check` (the log says `Terragrunt terragrunt version v1.2.4 has no hclfmt subcommand. hcl format --check is that check.`)
- `tofu fmt -check -recursive`
- a grep that fails on a 12-digit account id in `*.tf`, `*.hcl`, `*.md`, and `*.tftest.hcl` (lock files excluded). It printed nothing and the script continued.
- a grep that fails if `modules/eks` or `modules/messaging` contains `resource "aws_eks_`, `aws_sns_`, or `aws_sqs_`. It printed nothing.
- `diff -rq live/dev live/prod --exclude env.hcl`. It printed nothing.
- `tflint --init` then `tflint --recursive --minimum-failure-severity=error`. The final run printed `All plugins are already installed` and no issues. An earlier run the same day, after the unused-variable fix, used `--minimum-failure-severity=warning` and exited 0 with no output.
- Helm: template with no passwords failed, as required. Template with generated passwords rendered `name: agent-governance-postgres` and `sslmode=disable`. External hosts rendered `db.mock.internal`, `sslmode=require`, and `name: agent-governance-nats`, and did not render the in-cluster Postgres or Redis. `postgres.existingSecret=ag-test-db` rendered that name and did not render `kind: Secret`. The script would have exited non-zero if any of those greps failed. It then printed the plan skip.

## Live tests

None. A live plan was skipped on purpose. The script printed:

```
SKIP terragrunt run --all plan
reason: a live plan reads the S3 backend and the AWS API. This environment has no AWS credentials and must not obtain any. tofu test runs plan against mock_provider aws.
```

No `tofu apply` and no `aws` CLI call ran.

## User-perspective tests

What an operator can do today is run `bash deploy/terragrunt/scripts/install.sh` (or `make iac`) and read `aws_apply=skipped`. The script does not create a VPC, a database, or a cluster. After an AWS login the README names the bootstrap apply and `terragrunt plan`. Those commands were not run.

## Performance

No performance claim. The final `check.sh` finished in about 39 seconds on this machine with providers and the Trivy checks bundle already cached.

## Failures and negatives

The final `check.sh` did not fail. Earlier the same day, `tofu test` on `modules/network` failed because mocked ARNs used the account token `mock`, which the AWS provider rejects (`invalid account ID value`, regex `^(aws|aws-managed|third-party|aws-marketplace|partner-managed|\d{12}|cw.{10})$`). The mock defaults now use the token `aws`. That failure is not in the final log.

Trivy printed, for both severity passes, `Variable values were not found in the environment or variable files` and then a summary of 0 misconfigurations for each of the 10 modules. LOW and MEDIUM do not fail the job. The HIGH,CRITICAL pass uses `--exit-code 1` and exited 0 because the summary was 0.

gitleaks: `61 commits scanned`, `scanned ~1816891 bytes (1.82 MB) in 233ms`, `no leaks found`.

Not tested: `terragrunt run --all plan`, apply, bootstrap against AWS, the EKS resources (the module has none), SNS/SQS, the app-role SQL, and a Helm install into a cluster.

## Evidence

Final check log excerpts (2026-12-07T20:55Z):

```
== terragrunt hcl format --check
Terragrunt terragrunt version v1.2.4 has no hclfmt subcommand. hcl format --check is that check.
== tofu fmt -check
== no account ids
== stub modules create no cluster or queue
== dev and prod units match
```

```
== tflint
All plugins are already installed
```

```
== trivy config (HIGH and CRITICAL fail the job)
...
│ modules/state-backend     │ terraform │         0         │
...
- '0': Clean (no security findings detected)
== helm interface
SKIP terragrunt run --all plan
reason: a live plan reads the S3 backend and the AWS API. This environment has no AWS credentials and must not obtain any. tofu test runs plan against mock_provider aws.
```

The same 0-misconfiguration table was printed for `--severity LOW,MEDIUM`. `go test` output: `ok github.com/yansigit/agent-governance/testrig 0.004s`.
