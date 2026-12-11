# BUILD-REPORT — WP1b: one-day live run on AWS (EKS + control plane)

Branch: `feat/wp1b-eks-live`. Date: 2026-12-11. Account: the owner's lab
account (IAM user with AdministratorAccess), region `ca-central-1`.
Approved scope: bring the stack up for one day, run a game-day, collect
evidence and destroy everything the same day; budget US$5-15, AWS Budgets
alert at US$25 (`agov-lab-25usd`, created beforehand). Every resource
carried `purpose=experience-build-2026-12-11` (provider default tags via
`TG_EXTRA_TAGS`, the ALB via the controller's `defaultTags`, EBS volumes via
the StorageClass `tagSpecification`, ECR repos at creation).

All commands ran in a container (`wp1b-tools`: OpenTofu 1.13.11, Terragrunt
1.2.4, Helm 3.16.4 from `scripts/install-tools.sh`, kubectl 1.32, AWS CLI 2).

## Timeline (UTC)

| Time | Step |
|---|---|
| 18:14 | State backend (`bootstrap/`, S3 + DynamoDB + KMS, 17 resources) |
| 18:16 | `terragrunt run --all plan` (dev, Auth0 unit excluded): kms 2, network 33, eks 42, security-groups 15, rds 8, redis 6, messaging 17, iam 1 (mocked) |
| 18:18-18:20 | First apply: kms, messaging done; **network failed** (see finding 1) |
| 18:21-19:02 | Second apply after the fix: network, eks (42), security-groups (17), elasticache-redis (6), rds-postgres (8), iam (7), control-plane (values only) |
| 18:44 | Nodes NotReady: CNI image pull timed out (finding 2); fixed, nodes Ready |
| 19:03-19:33 | Cluster add-ons and the control plane (`install.sh`): gp3 StorageClass, AWS Load Balancer Controller (IRSA), DB secret from Secrets Manager, `governance_app` role on RDS, Helm release, console ALB (findings 3-5) |
| 19:33 | Evidence: ALB `/login` 200, API `/healthz` 200, NATS streams, SNS→SQS round trip |
| 19:34-19:40 | Game-day (`gameday.sh`) |
| 19:41- | Teardown (see below) |

## What ran

- **EKS 1.36** (`modules/eks`, now real): API auth mode, Secrets envelope
  encryption with the kms unit key, private endpoint plus a public endpoint
  limited to the operator /32, managed node group 2 x t3.medium (AL2023),
  add-ons vpc-cni, coredns, kube-proxy, aws-ebs-csi-driver, IRSA provider.
- **IRSA**: EBS CSI controller and AWS Load Balancer Controller each ran on
  their own role (`kube-system/ebs-csi-controller-sa`,
  `kube-system/aws-load-balancer-controller`); the gp3 PVCs (NATS,
  gateway state) were provisioned and the ALB was created through them.
- **RDS PostgreSQL 16.16** (KMS-encrypted, private, IAM auth, Performance
  Insights) with the master password managed by RDS in Secrets Manager;
  `governance_app` created as NOSUPERUSER NOBYPASSRLS by an in-cluster Job.
- **ElastiCache Redis 7.1** (encryption at rest and in transit, AUTH token in
  Secrets Manager). The control plane does not use Redis yet; it was created
  and destroyed, not exercised.
- **SNS FIFO → SQS FIFO** (`messaging`): a message published to
  `ag-dev-audit.fifo` was received from the audit queue and deleted.
- **Control plane on EKS** (Helm chart, external RDS): api + gateway pod,
  console, NATS JetStream (`AGENT_EVENTS`, `AGENT_EVENTS_DLQ`), OTel
  collector, Tempo, Loki, Prometheus, Grafana; images built from this branch
  and pushed to ECR. Console behind an internet-facing ALB with
  `inbound-cidrs` = the operator /32.

Evidence: `evidence/cluster-state.txt`, `evidence/alb.txt`,
`evidence/gameday-eks.json`, `evidence/gameday-eks.log`,
`evidence/teardown.txt` (account id masked as `<acct>`).

## Game-day

| Fault | Recovery |
|---|---|
| Delete the control-plane pod (api + gateway) | Ready again in **4.4 s** on the same node; ALB `/login` 200 |
| Terminate the EC2 instance running it | Control plane Ready on the replacement node after **376 s**; node group back to 2 Ready nodes after 378.5 s; ALB `/login` 200 throughout (console ran on the other node) |

Why 376 s: the api/gateway Deployment is one replica by design (one CA per
cluster) and keeps its CA on an RWO EBS volume, which is zonal. The pod
could not move to the surviving node in the other AZ; it waited for the
node group to launch a replacement in the same AZ. Moving the CA to Secrets
Manager (or EFS) would let it reschedule anywhere; not done here.

## Findings the live run produced (fixed on this branch)

1. **KMS key policy** allowed SNS and SQS but not CloudWatch Logs, so the
   KMS-encrypted VPC flow-log group could not be created. Added a
   `logs.<region>.amazonaws.com` statement scoped by encryption context.
2. **Security groups lost their rules.** The modules declared
   `ingress = []` / `egress = []` inline *and* standalone rule resources; on
   the second apply the provider deleted the standalone rules. The VPC
   endpoint group ended with no rules, so nodes could not pull the VPC CNI
   image from ECR and stayed NotReady. Inline lists removed (kept only on
   `aws_default_security_group`, where they lock the default group down).
3. **Helm NATS config**: Helm turns large integers into floats, so
   `max_memory_store` rendered as `6.7108864e+07` and nats-server would not
   start. Now `| int64`.
4. **Helm gateway env**: the gateway container had no
   `GOVERNANCE_APP_DATABASE_URL` (Compose sets it) and crash-looped.
5. **RDS app role**: `files/init.sh` uses `ALTER ROLE … NOSUPERUSER
   NOBYPASSRLS`, which the RDS master (rds_superuser) may not run.
   `install.sh` creates the role, alters only LOGIN/PASSWORD and asserts
   NOSUPERUSER/NOBYPASSRLS in SQL.
6. **Versions**: Postgres 16.8 is no longer offered (16.16 used); Kubernetes
   1.32 is in EKS extended support (6x control-plane price), so dev and prod
   pin 1.36.

## Not done

- Argo CD delivery (Helm was installed directly), a managed node group
  version upgrade, Auth0 unit, Redis use by the control plane, the IRSA
  roles from the `iam` unit attached to the chart's service accounts.
- Load test; the game-day is two faults on one cluster.

## Teardown and sweep

| Time (UTC) | Step |
|---|---|
| 19:41 | Ingress deleted (controller removed the ALB), Helm release and PVCs deleted (EBS CSI deleted both volumes), LB controller uninstalled |
| 19:42-20:01 | `terragrunt run --all destroy`: control-plane 0, iam 7, rds 8, messaging 17, redis 6, security-groups 17, eks 42, network 33, kms 2 |
| 20:02 | Bootstrap destroy stopped at the lock table: DynamoDB deletion protection was on. The first attempt had already removed 15 of its 17 resources; `deletion_protection_enabled` now follows `ephemeral`, then apply (recreated 15) + destroy (17) |
| 20:02 | ECR repositories `agent-governance/{api,gateway,console}` deleted with their images |
| 20:04 | Region sweep (`evidence/teardown.txt`) |

Sweep result for `ca-central-1`:

- Nothing left from the run in EKS, EC2 (instances, volumes, NAT, EIPs),
  ELB (load balancers, target groups), VPC (only the account's two
  pre-existing VPCs remain), RDS (instances, manual snapshots),
  ElastiCache, SNS, SQS, Secrets Manager (0-day recovery), ECR, S3,
  DynamoDB, IAM roles/policies/OIDC providers (global).
- The resource-groups tagging index still listed ARNs with the run's tag;
  each was checked directly and returned NotFound / `deleted` (stale index
  entries).
- Left behind and removed by hand: the RDS-created log group
  `/aws/rds/instance/ag-dev-postgres/postgresql` (RDS creates it, Terraform
  does not manage it).
- Two KMS keys are `PendingDeletion` until 2026-12-18 (7-day minimum; the
  state-backend key was rescheduled from 30 to 7 days and its window now
  follows `ephemeral` in code). Keys pending deletion are not billed.
- Pre-existing resources from other labs in the account (37 tagged ARNs in
  the baseline taken before the run) were not touched.

## Cost

Resources existed for about 1.8 hours (state backend 18:14 to 20:03; the
EKS control plane about 18:30 to 19:58). Cost Explorer had not posted any
cost for 2026-12-11 at the end of the run (`evidence/cost-explorer-20261211.txt`:
total 0.0, estimated) and the `agov-lab-25usd` budget showed actual spend
0.0. Estimate from the hours used and ca-central-1 on-demand rates (EKS
control plane, 2 to 3 x t3.medium, one NAT gateway plus image pulls through
it, 6 interface endpoints in 2 AZs, db.t4g.micro, cache.t4g.micro, one ALB
for about 10 minutes, CloudWatch log ingestion): **about US$1-2**, well
under the US$5-15 approval and the US$25 alert. Re-check Cost Explorer for
2026-12-11 after it settles.
