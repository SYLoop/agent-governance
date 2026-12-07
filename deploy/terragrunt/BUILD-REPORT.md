# BUILD-REPORT

Package: deploy/terragrunt, plus the Helm values the control-plane module renders
Component: WP1a — Terragrunt/OpenTofu install for the control plane and its AWS dependencies
Date: 2026-12-07
Commit: layout `2f9af4c28902313558d1d034f5a6dfd2e57c85a8`. Offline checks and the `iac` job `09a4dbfb92243bf0a118cb76d8ad9119f60ed23f`. Both are on `wp1a-terragrunt`, based on `4583b759ddb23678df1a8f69363a9f27d069ca5d`. The commands below ran on that working tree before this report was committed.

## What was built

A Terragrunt 1.2 layout that can deploy the control plane's AWS dependencies once an AWS login exists, and that can be checked without one.

`root.hcl` is the DRY remote state (S3, encryption, DynamoDB lock) and the AWS provider. `bootstrap/` creates that bucket and lock table with a local backend, so the first apply does not need a second bucket. `live/dev` and `live/prod` differ only in `env.hcl`. Unit files are identical. Bucket and lock names come from `TG_STATE_BUCKET`, `TG_STATE_LOCK_TABLE`, and `TG_STATE_REGION`. The defaults are placeholders. No account id is in the tree.

Modules: `kms`, `network` (NAT off by default, VPC endpoints instead), `security-groups` (no `0.0.0.0/0`), `rds-postgres` (private, encrypted, deletion protection, managed master secret), `elasticache-redis` (at rest and in transit, AUTH token in Secrets Manager, custom parameter group), `iam` (IRSA roles only when an OIDC provider ARN is set), `state-backend`, and `control-plane` (Helm values, no passwords). `eks` and `messaging` are stubs: they publish the names WP1b and WP1c will use and create no AWS resources.

The Helm chart grew an external Postgres/Redis path and `postgres.existingSecret`. The laptop path still renders in-cluster Postgres and Redis with `sslmode=disable`. API and gateway replicas stay 1. NATS stays in-cluster.

`bash deploy/terragrunt/scripts/install.sh` is the one-command check. It runs the offline validation and prints `aws_apply=skipped`. `make iac` calls it. The CI job `iac` runs the same script, and `ci-gate` requires that job.

## Commands

Working directory: `/agent/repos/agent-governance/deploy/terragrunt` unless noted. Toolchain installed by `scripts/install-tools.sh` into `~/.local/bin`: OpenTofu v1.13.11, Terragrunt v1.2.4, TFLint v0.66.0, tflint-ruleset-aws v0.50.0, Trivy v0.77.0, Helm v3.16.4+g7877b45. Providers from the lock files: hashicorp/aws v6.75.0, hashicorp/random v3.9.1. `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_SESSION_TOKEN`, and `AWS_PROFILE` were unset. `AWS_EC2_METADATA_DISABLED=true`.

```sh
bash deploy/terragrunt/scripts/check.sh
```

Also, from the repository root, after installing Go 1.27.4 and gitleaks 8.30.1:

```sh
go test ./testrig/ -count=1 -run 'TestCIWorkflow|TestReleaseGatesDocument'
gitleaks detect --source . --redact --config .gitleaks.toml --exit-code 1
```

A separate tflint invocation, before the final `check.sh`, used `--minimum-failure-severity=warning` and the absolute config path. The script itself uses `--minimum-failure-severity=error`.

## Test results

`check.sh` exited 0. Ten modules validated. `tofu test` was 19 passed, 0 failed. TFLint printed `All plugins are already installed` and no issues. Both Trivy severities reported 0 misconfigurations on all 10 modules. The Helm templates rendered. The live plan was skipped. Detail is in `deploy/terragrunt/TEST-REPORT.md`.

`go test` printed `ok github.com/yansigit/agent-governance/testrig`. gitleaks printed `no leaks found` after scanning 61 commits.

## Evidence

Command output quoted in `deploy/terragrunt/TEST-REPORT.md` is from `/tmp/wp1a/check-final.log` on this machine, 2026-12-07T20:55Z. CI on the pull request is the reviewer-facing copy of the same script.

## Honest negatives

No `tofu apply`. No `terragrunt run --all plan` against AWS or S3. No AWS credentials were present, and none were requested. The EKS module creates no cluster, node group, OIDC provider, VPC CNI, EBS CSI driver, or load balancer controller. The messaging module creates no SNS topic and no SQS queue. The Postgres app role SQL in `deploy/helm/agent-governance/files/init.sh` is not applied. Helm was templated, not installed into a cluster. Terragrunt 1.2.4 has no `hclfmt` subcommand; the check that ran is `terragrunt hcl format --check`. Trivy used the checks bundle already in `/home/ubuntu/.cache/trivy/policy/content` (downloaded earlier the same day as 234.57 KiB). Mock plans use the account token `aws` in ARNs because the AWS provider rejects other non-numeric account tokens, and a 12-digit account id is not committed.

## Out of scope

WP1b (EKS resources, live plan, runbook, apply). WP1c (SNS, SQS, DLQ, NATS load test). WP1d (GitLab CI). Argo CD. The app-role SQL. Substituting a real image registry.
