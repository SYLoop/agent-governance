# Terragrunt

Customer self-host path for the control plane on AWS. This tree is OpenTofu modules composed by Terragrunt. It does not apply, and it does not read AWS credentials.

`bash deploy/terragrunt/scripts/install.sh` is the one-command check. It runs the offline validation and then stops. Apply, a live plan, the state bucket, and the EKS cluster wait for an AWS login (WP1b).

## Layout

| Path | What it is |
|---|---|
| `root.hcl` | Remote state (S3 + DynamoDB lock) and the AWS provider. Live units include this file |
| `bootstrap/` | `modules/state-backend` with a local backend. This unit creates the state bucket and the lock table. It is not included from `root.hcl` |
| `live/dev/`, `live/prod/` | Environments. They differ only in `env.hcl`. The unit files are the same |
| `modules/kms` | Customer managed key, rotation on, 30-day deletion window. The key policy lets this account's IAM grant use of the key, and lets SNS and SQS encrypt in this account |
| `modules/network` | VPC, public and private subnets, gateway and interface endpoints, flow logs. NAT is off unless the environment turns it on |
| `modules/security-groups` | Postgres, Redis, control plane, and ALB groups. No `0.0.0.0/0` |
| `modules/rds-postgres` | Private Postgres 16, encrypted, deletion protection on, master password in Secrets Manager |
| `modules/elasticache-redis` | Redis 7, encryption at rest and in transit, AUTH token in Secrets Manager |
| `modules/iam` | IRSA roles for api, gateway, and console. Empty until an OIDC provider ARN is set |
| `modules/state-backend` | Versioned, encrypted state bucket, access logs, public access block, and the `LockID` table |
| `modules/control-plane` | Helm values for `deploy/helm/agent-governance`. No passwords |
| `modules/eks` | Stub. Outputs the names WP1b will use and creates no cluster |
| `modules/messaging` | SNS FIFO topics and SQS FIFO queues for audit and alert fan-out, dead-letter queues, redrive policies, and least-privilege IAM policies. Encrypted with the kms module key. NATS subjects are outputs; the broker stays in the Helm chart |

`TG_STATE_BUCKET`, `TG_STATE_LOCK_TABLE`, and `TG_STATE_REGION` name the backend. The defaults are placeholders (`agent-governance-tfstate-placeholder`, `agent-governance-tfstate-lock`, `us-east-1`). Do not commit an account id. The image registry in `env.hcl` is `ecr-placeholder.dkr.ecr.us-east-1.amazonaws.com/agent-governance`.

Do not pass `--backend-bootstrap`. That flag would create a second bucket and it needs credentials this tree does not have.

## Checks

Tools are pinned in `scripts/install-tools.sh`: OpenTofu 1.13.11, Terragrunt 1.2.4, TFLint 0.66.0 with `tflint-ruleset-aws` 0.50.0, Trivy 0.77.0, Helm 3.16.4.

```sh
bash deploy/terragrunt/scripts/install-tools.sh
bash deploy/terragrunt/scripts/install.sh
```

`make iac` runs the same check. The CI job is `iac`, and `ci-gate` requires it.

Terragrunt 1.2.4 has no `hclfmt` subcommand. The format check is `terragrunt hcl format --check`.

`tofu test` plans every module with `mock_provider "aws"`. A live `terragrunt run --all plan` is skipped: it reads the S3 backend and the AWS API.

Trivy config fails the job on **HIGH** or **CRITICAL** (`--severity HIGH,CRITICAL --exit-code 1`). LOW and MEDIUM are printed and do not fail the job. Unknown severity does not fail the job. There is no exception list.

## After an AWS login

1. Set `TG_STATE_BUCKET`, `TG_STATE_LOCK_TABLE`, and `TG_STATE_REGION`.
2. Apply `bootstrap/` with its local state file, and keep that file out of git.
3. From `live/dev` or `live/prod`, run `terragrunt plan`. Do not pass `--backend-bootstrap`.
4. The `messaging` unit is part of that plan. This tree does not apply it. SNS, SQS, and the dead-letter queues stay uncreated until that login.
5. The `eks` unit still creates nothing. WP1b fills in the cluster, the node group, IRSA's OIDC provider, the VPC CNI, the EBS CSI driver, and the AWS Load Balancer Controller. That package stops at plan and a runbook until the same login.
6. The Postgres app role is not created here. WP1b applies the same SQL as `deploy/helm/agent-governance/files/init.sh`.
7. Replace the image registry placeholder with the account's registry. Do not commit the account id.

Passwords stay in Secrets Manager. They are not Terraform outputs and they are not Helm values. The chart's `postgres.existingSecret` is how WP1b will point the pods at a Secret created from those values.
