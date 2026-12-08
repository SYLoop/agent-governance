# Branch Gap-Closure Plan (2026-12-06)

Source: Branch AI DevOps & Reliability Engineer gap review (job 337881, audit PASS 4/5, packet held in gap-review). The user directed on 2026-12-06 that the fillable gaps be woven into the existing build as a project and handed to the builder, the same pattern as the Serve Robotics plan (docs/design-serve-gaps-plan.md).

Design choice: every fillable gap lands inside the agent-governance product itself, as one new work package (WP6). The product is real, multi-component, and already has CI, a control plane with audit/usage event streams, an endpoint agent, and a console — so release discipline, DORA metrics, deployment inventory, and datastore scale are load-bearing features of the product, not exercises bolted on the side. The interview story stays coherent: one product, its release and operations platform built from scratch.

## Gap → build mapping

| # | Gap | Build | Package |
|---|---|---|---|
| 1 | 7+ years in DevOps/platform/infrastructure | Standing years gap — accepted, not project-fixable | — |
| 2 | CloudFormation | CloudFormation deployment path for the control plane (below) | WP6 |
| 3 | High-volume SQL/NoSQL datastore management | Datastore scale package on the control plane's PostgreSQL + Redis, including the Postgres performance lab (6f.1) | WP6 (shares the Postgres work with the Omnissa 358657 in-design rows) |
| 4 | Release practices and standards (progressive delivery, rollback, release tracking, deployment inventory) | Staged-rollout release system for the endpoint agent + deployment inventory in the control plane | WP6 |
| 5 | CI/CD pipeline standards, guardrails, quality gates, release tracking | Pipeline standards package: reusable workflows, gate policy, release ledger | WP6 |
| 6 | On-demand environments spun up per branch or PR | Ephemeral PR environments for the full control-plane stack | WP6 |
| 7 | DORA metrics framework ownership | DORA service + console dashboard fed by the product's own release/audit events | WP6 |
| 8 | Building practices from scratch | WP6 as a whole: the standards, runbooks, metrics, and release system are created for a product that had none; the design + standards docs are the evidence | WP6 |
| 9 | Mentoring engineers on operational practices | Leadership item — not side-project fillable, accepted | — |
| 10 | Delivery roadmap with engineering leadership | Leadership item — not side-project fillable, accepted | — |
| 11 | Runbook authorship | Operations runbook set, exercised in a game-day | WP6 |

## WP6 — Release & Operations Platform (new)

Repo: this repo (agent-governance). Sequencing: after WP0.5 completes; it builds on the console (component 8), the install (component 9), the audit log (component 2), and the endpoint agent. BUILD-REPORT + TEST-REPORT per sub-package, CI green before merge, same rules as the rest of the build.

### 6a. Pipeline standards (gap 5)
- Extract the repo's CI into versioned, reusable GitHub Actions workflows (build, format, lint, unit, integration, e2e, security scan) with a written pipeline standard in docs/: what gates exist, what each gate blocks, how a gate is waived (never silently), and how the standard is versioned.
- Release tracking: every merge to main produces a release record (version, commit range, gate results); changelog generated from the release ledger, not hand-written.
- Evidence: the standard doc + the release ledger for the WP6 releases themselves.

### 6b. Progressive delivery + deployment inventory (gap 4)
- Endpoint-agent releases roll out in rings (canary endpoints first, then widening percentages), driven by the control plane's policy/registry; health signals from agent heartbeats gate promotion; a failed ring triggers automatic rollback to the previous version.
- Deployment inventory: the registry answers "which endpoint runs which agent version, since when, from which release" at any moment; inventory is queryable in the console.
- Evidence: a staged rollout executed against the live-agent test rig endpoints, with one induced failure rolled back automatically; BUILD/TEST reports include the rollout timeline.

### 6c. DORA metrics (gap 7)
- A DORA service computing the four metrics from the product's own event streams: deployment frequency (release-ledger events), lead time for changes (commit timestamp → production-ring deploy), change failure rate (rollbacks + kill-switch activations over releases), MTTR (incident open → resolve, from the incident/kill-switch event stream).
- Console dashboard page with per-period trends; metric definitions documented (what counts as a deployment, a failure, an incident) so the numbers are defensible.
- Evidence: dashboard running on the project's own WP6 release history.

### 6d. Ephemeral PR environments (gap 6)
- Each PR can spin up the full control-plane stack (services + PostgreSQL/Redis/NATS via the install path) in an isolated environment, seeded with fixture tenants/endpoints; e2e runs against it; the environment is torn down on PR close/merge.
- Evidence: measured spin-up and teardown times in the TEST-REPORT; at least one PR demonstrably tested only in its ephemeral environment.

### 6e. CloudFormation deployment path (gap 2)
- A CloudFormation implementation of the control-plane deployment on AWS, as the second IaC dialect beside the Terragrunt path: VPC, ECS Fargate service, RDS PostgreSQL, ElastiCache Redis, ALB, IAM roles/policies, SSM parameters for secrets references. No long-lived credentials in templates.
- Exercised end to end: stack create, a rolling update, drift detection run, and a rollback; timings and the drift report go in the BUILD-REPORT.
- Gate: runs against the user's AWS account only under the same rules as WP1b (his login; no credentials handled by the builder).

### 6f. Datastore scale package (gap 3)
- Load work on the control plane's own stores: sustained audit/spend event ingestion benchmark against PostgreSQL (time partitioning, PgBouncer pooling, index strategy), and Redis at volume for the endpoint event path. Measure and report throughput/latency before and after each change (EXPLAIN ANALYZE evidence, matching the Omnissa Postgres-tuning row so one package serves both gap sets).
- A written scaling note: measured ceiling, the next bottleneck, and the documented path past it.
- Evidence: benchmark harness in-repo, numbers in the TEST-REPORT.

### 6f.1 Postgres performance lab (Derek, 2026-12-07)

Folded into the datastore scale package (6f). Not a separate repository and not a separate design. The lab runs against PostgreSQL 16, either a container or a service on the builder.

- EXPLAIN ANALYZE benchmarks with before/after evidence.
- Indexing experiments.
- A zero-downtime expand/contract migration demo.
- A load test producing real RPS and concurrency numbers.

Acceptance:

- The load test reports real measured RPS and concurrency figures.
- The migration demo shows zero downtime: continuous traffic during expand, backfill and contract, with an error/failed-request count of 0 recorded.
- The tuning benchmarks include before and after EXPLAIN ANALYZE output committed as evidence.

### 6g. Runbooks + game-day (gaps 8, 11)
- Runbook set for the product: deploy, rollback, incident response, upgrade, backup/restore, DR. Each runbook is written against the real system (real commands, real dashboards).
- One live game-day: induce a failure (bad rollout or killed service), run the incident + rollback runbooks end to end, and file the timeline as evidence; runbooks corrected where the game-day showed them wrong.

## What this does not claim
- Years thresholds and the two leadership gaps stay gaps; the plan never inflates them.
- CloudFormation and datastore evidence is this product's own scale, stated with its real numbers — not Branch-scale claims.
