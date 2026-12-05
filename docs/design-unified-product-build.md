# Design — Unified Product Build (backlog consolidation)

Status: dispatched 2026-12-05 (user direction). Owner: Seongbin Yoon.
Orchestrator: grokbot. Verifier: Muse (verifies against origin/main + CI,
never from reports alone).

## Why this exists

The side-project backlog (~/workspace/job-hunt-automation/side-project-backlog.md)
has accumulated gap items from ~30 job applications. The user's direction
(2026-12-05): combine ALL open backlog items into ONE design, build it as a
real product (development + deployment, not just code), and close as many
gaps per build as possible. The spine is the user's earlier decision
(2026-12-05, Hatch 360196 gap review): "combine the side projects later into
one actual product."

The product: the **Agent Control Plane** (design-agent-control-plane.md)
promoted from a lab build to a deployed product on AWS, with the platform
pieces around it (IaC, portal, observability, messaging) built as product
infrastructure rather than demos.

## Rules that bind every work package

- Honest scope: everything ships as personal-project / sole-operator product
  work. Nothing may be described as employer production experience.
- No user cloud credentials on the builder side, ever. Steps that need the
  user's AWS/GCP/Microsoft login are packaged as runbooks and STOP at the
  gate (precedent: EKS Operations Drill, Golden Image Factory AZDO run).
  The orchestrator reports the gate; Muse + user run the gated step.
- Every work package ends with a BUILD-REPORT.md in its directory: what was
  built, commands run, test results, evidence (metrics, screenshots of
  dashboards where relevant, before/after numbers), and honest negatives.
- All work lands in this repo (yansigit/platform-labs) — see the GitHub
  sync protocol in the dispatch message.

## WP0 — Finish and verify in-flight builds (do first)

Two designs were dispatched 2026-12-04 and their build state is not fully
verified:

1. **Agent Control Plane** (design-agent-control-plane.md) — report actual
   state; finish anything incomplete to the design's acceptance criteria.
2. **Batch & Stream Processing** (design-batch-stream-processing.md) —
   components were observed on origin/main (Flink scale tests, Spark
   47.2M-row report, Airflow CI). Verify completeness against the design
   and finish gaps.

Deliverable: a status section in each project's BUILD-REPORT.md (or a new
COMPLETION-REPORT.md) stating done / partial / missing per design section.

## WP1 — Unified Product Platform (the spine)

Deploy the Agent Control Plane as a real, running product on AWS EKS, with
production-pattern infrastructure. Sub-packages:

### WP1a — Terragrunt IaC foundation
- Migrate the platform's Terraform/OpenTofu modules (EKS drill modules,
  Multi-Region GitOps modules) to **Terragrunt**: DRY root config, remote
  state (S3 + DynamoDB lock), environment hierarchy (dev / prod), module
  composition, `terragrunt run-all` plans in CI.
- Closes: **Terragrunt** (SPS Commerce 360203 gap 2).

### WP1b — EKS live operations package
- Build on the shipped EKS Operations Drill package: provision the product
  EKS cluster with the WP1a Terragrunt stack, deploy the Agent Control
  Plane via Argo CD, exercise IRSA, VPC CNI, EBS CSI, AWS Load Balancer
  Controller, a managed node group upgrade, and a documented teardown /
  rebuild drill.
- The LIVE apply is gated on the user's AWS login session (account
  682420200839). Builder delivers everything up to `terragrunt plan`
  output + the runbook; the apply runs with Muse + user.
- Closes (to live-operation scope): **EKS operation** (SPS 360203 gap 3),
  **AWS depth** (SPS gap 6 — VPC, EC2 (node groups), ECS where used, S3,
  IAM), **cloud networking depth** (EA 360207 gap 4 — VPC/subnet/NAT/ALB
  design documented from the actual build), **application migration**
  (EA gap 6 — document the workload's migration onto EKS as the
  modernization case study).

### WP1c — AWS messaging + NATS
- Add SNS + SQS to the product (agent event fan-out + dead-letter queues)
  and NATS (in-cluster agent messaging), each with a load/ordering test
  and a short comparison note (when each is used and why).
- Closes: **AWS Kinesis/SNS/SQS/NATS** (Hatch 360196 gap 6; Kinesis covered
  by the Real-Time Data Platform's Kafka/CDC design decision note — state
  the equivalence explicitly in the comparison note rather than building a
  second streaming stack).

### WP1d — GitLab CI mirror
- Mirror this repo to GitLab (free tier) and implement the product's CI
  pipeline in **GitLab CI** (build, test, scan, image publish) alongside
  the existing GitHub Actions, with a parity report.
- Closes: **GitLab CI** (confirmed-missing 2026-12-05; user uses GitHub
  Actions at work — this is project-scope GitLab experience).

## WP2 — Backstage developer portal

- Self-hosted **Backstage** instance for the product: software catalog
  populated from this repo's components (catalog-info.yaml per project),
  scaffolder templates (new service, new agent endpoint), TechDocs wired
  to the design docs, and the Golden Image Factory + Agent Control Plane
  as catalog citizens.
- Deploy it on the WP1 cluster (or the shared-services stack until WP1b's
  live apply lands).
- Closes: **Backstage** (SPS 360203 gap 4 — pairs with the user's real
  in-house portal operation at Co-operators), **internal developer
  platform / self-service tooling** (EverCommerce 337877 unconfirmed row).

## WP3 — OpenTelemetry observability

- Instrument the Agent Control Plane and the Real-Time Data Platform
  services with **OpenTelemetry** (traces, metrics, logs): OTel Collector
  deployment, trace backend (Tempo or Jaeger), metrics into Prometheus +
  Grafana dashboards, one end-to-end trace story documented (a request
  crossing three services), and a Datadog-vs-OTel comparison note grounded
  in what the build actually showed.
- Closes: **OpenTelemetry** (Hatch 360196 gap 5; SPS 360203 gap 5),
  **Prometheus/Grafana hands-on** (partial row, 2026-11-27).

## WP4 — Remaining backlog sweep

- **Kubernetes NetworkPolicy half** of the network-segmentation item
  (MaintainX 343002; the host-firewall half shipped with Golden Image
  Factory): Cilium NetworkPolicies on the product cluster with a
  deny-by-default tenant policy and a connectivity test matrix.
- **GCP hands-on mini**: deploy one small product component (e.g. the
  Backstage frontend or a stateless API) to Cloud Run + GKE Autopilot
  trial, documented. GATED: needs the user to create a GCP project +
  billing; builder prepares everything up to that gate.
  Closes (project scope): **GCP hands-on** (Hatch gap 3; EA gap 7).
- **Low-latency live-event simulation**: a WebSocket fan-out load test
  against the Agent Control Plane's persistent-connection layer (10k
  concurrent connections, latency percentiles published) written up as
  the live-services case study. Partial close only — state the boundary
  honestly in the report.
  Addresses: **gaming / live-event domain** (Hatch gap 9; EA gap 8).
- **DB security add-on**: extend the Agent Control Plane's PostgreSQL
  work with a security pass (row-level security tests, encryption at
  rest/in transit verification, audit-log evidence export).
  Addresses: **DB tuning + security** (EA gap 5, remainder after ACP).

## Explicitly out of scope for the builders

- Anything requiring the user's personal logins (AWS apply, GCP project
  creation, AZDO org) — package as runbooks and stop at the gate.
- The AZDO live pipeline run for Golden Image Factory (already gated on
  the user's Microsoft sign-in; unchanged).
- Unconfirmed backlog rows that are questions for the user, not builds
  (e.g. Kubernetes operator patterns, cryptography) — leave them; Muse
  handles confirmations in chat.
- The 8+ years experience gap (SPS gap 1) — not project-fixable; accepted.

## Gap coverage map

| Gap | Source | Closed by | Scope after build |
|---|---|---|---|
| Terragrunt | SPS 360203 #2 | WP1a | project-backed, real usage |
| EKS operation | SPS 360203 #3 | WP1b | live operation, sole-operator scale |
| Backstage | SPS 360203 #4 | WP2 | built + operated, project scope |
| OpenTelemetry | SPS 360203 #5, Hatch #5 | WP3 | full tool close |
| AWS depth | SPS 360203 #6 | WP1b | live product operation; scale delta remains |
| GitLab CI | Hatch/EA 2026-12-05 | WP1d | project scope |
| SNS/SQS/NATS | Hatch #6 | WP1c | project-backed |
| Cloud networking depth | EA #4 | WP1b | evidenced by the VPC build |
| DB tuning + security | EA #5 | ACP + WP4 | project-backed |
| Cloud migration | EA #6 | WP1b | documented case study |
| GCP hands-on | Hatch #3, EA #7 | WP4 (gated) | project scope |
| Gaming/live-event domain | Hatch #9, EA #8 | WP4 | partial, boundary stated |
| NetworkPolicy half | MaintainX 343002 | WP4 | full close of the item |
| Prometheus/Grafana | 2026-11-27 list | WP3 | hands-on close |
| IDP / self-service tooling | EverCommerce 337877 | WP2 | project-backed |

## Build order

WP0 → WP1a → WP3 → WP2 → WP1c → WP1d → WP4 → WP1b live apply (gated,
whenever the user's AWS session happens; the package itself is built in
WP1a/WP1b order position 2).
