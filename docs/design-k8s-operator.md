# Design — Kubernetes Operator: Agent Fleet Controller

Status: DRAFT, 2026-12-07. Add-on to the agent-governance product (private repo `yansigit/agent-governance`). It is the in-cluster executor for the WP6 progressive-delivery design (Branch plan §6b): the control plane decides rollout policy, the operator executes it inside the cluster.

## Goal

Build one real Kubernetes operator — a Go controller that owns `AgentFleet` custom resources and reconciles endpoint agents to the desired version in rollout rings, with automatic rollback on failed health signals. The experience being built is operator development itself (CRDs, reconcile loops, status conditions, RBAC, admission control), on a controller that a real product's release system depends on.

## Gap coverage

| Theme | Job | Gap (JD wording, condensed) | Component that covers it |
|---|---|---|---|
| Kubernetes operators / controllers | GitLab 362383 | Kubernetes operator and controller patterns | The whole operator (§1–§3) |
| Release practices and standards (partial, supporting) | Branch 337881 | Progressive delivery, rollback, deployment inventory | §2 ring rollout + rollback; §3 inventory via status |
| Distributed systems fundamentals (partial, supporting) | Grafana Labs 369639 | Reconciliation as the distributed-systems primitive | §2 level-triggered reconcile design |

## Architecture

- **Controller runtime: controller-runtime (Go).** The standard library for Go operators; Kubebuilder scaffolding is used to generate the project layout and the CRD manifests, and the generated code is committed (not hand-edited). The operator is one controller binary; no second controller is smuggled in.
- **CRDs (one primary, one supporting).**
  - `AgentFleet` (primary): spec holds `desiredVersion` (agent version string), `replicas` (endpoint count), `rollout` (ring policy: ring sizes or percentages, pause-between-rings, health gate), and `fleetSelector` (which endpoints belong to this fleet). Status holds per-ring state (which ring is live, which version each ring runs, last rollout timestamp), conditions (`Available`, `Progressing`, `Degraded`), and the observed generation. The status is the deployment inventory WP6 needs: "which endpoint runs which version, since when" is answerable from the fleet status without querying the control plane.
  - `AgentEndpoint` (supporting, status-only): one resource per endpoint, created by the operator, carrying the endpoint's current version, health, and last heartbeat. The operator owns these; humans do not create them by hand.
- **Reconcile loop (level-triggered, the design point).** The controller watches `AgentFleet` resources and the Deployments/DaemonSets it owns. On each reconcile it computes desired state (which version each ring should run) from the spec, compares it with observed state (what each ring actually runs, from `AgentEndpoint` statuses and pod labels), and takes the minimal action to close the gap (create/update the next ring's workload, wait for its health gate, then proceed). A failed health gate stops the rollout at the current ring and, after the configured threshold, rolls the ring back to the previous version automatically — the rollback path is a first-class reconcile branch, not an afterthought, and it is the behavior the acceptance tests prove. Finalizers guard fleet deletion (endpoints are drained, not orphaned). The design note records the edge cases explicitly: a fleet whose spec changes mid-rollout (the new spec wins, the old rollout is abandoned and recorded), and an endpoint that never becomes healthy (ring stays pinned, fleet goes `Degraded`, alert fires).
- **Relationship to WP6 (boundary, stated plainly).** The control plane (WP6 §6b) owns rollout *policy* — rings, health signals, promotion decisions — and writes it into the `AgentFleet` spec. The operator owns *execution* — it makes the cluster match the spec and reports status back. The operator never phones the control plane for decisions during a reconcile; if the control plane is down, the operator keeps the last spec applied and reports `Degraded` on its status. This boundary is what makes the operator independently testable with envtest and is the reason the operator is a separate design rather than a WP6 sub-bullet.
- **Admission and RBAC.** A validating webhook (phase 2, after the core controller is proven — the design says so explicitly rather than promising it in v1) rejects invalid fleet specs (ring percentages not summing to 100, unknown versions). RBAC is least-privilege and in-repo: the operator can manage only its own CRDs and the workloads it owns, in its own namespace(s).
- **Testing.** envtest for the reconcile logic (real API server, fake workloads): create a fleet → endpoints converge; bump the version → rings roll out in order; kill a ring's health → rollout stops and rolls back. Unit tests for the ring-math (pure functions, no cluster). One e2e test against the k3s target with a real fleet.
- **Deployment.** Containerized; GitHub Actions build → GHCR → Argo CD (the operator's own Argo CD application, installing the CRDs first — CRD installation order is documented because it is the known footgun). The operator runs in the same k3s target as the other platforms; the EKS drill cluster is a second target once WP1b lands.

## Build order

1. CRD schemas first (reviewed before code — the schema is the API contract).
2. Controller skeleton (Kubebuilder) + reconcile loop for the happy path (create fleet → converge); envtest green.
3. Ring rollout + health gate + automatic rollback; the failure-path envtest.
4. `AgentEndpoint` status resources + the inventory query (a small CLI or console read path — pick one, document it).
5. Validating webhook (phase 2).
6. GitOps path; e2e against k3s; runbook.

## Deliverables

- `operator/` — Go controller, CRDs, RBAC manifests, webhook (phase 2), envtest suite.
- `operator/RUNBOOK.md` — stuck rollout, manual ring intervention, CRD upgrade procedure, operator outage behavior (fleets keep running; no new rollouts until the operator returns — documented and tested).
- BUILD-REPORT with the envtest and e2e evidence.

## Acceptance criteria (all must be evidenced)

- envtest green: fleet creation converges endpoints; a version bump rolls out ring by ring in order; a failed health gate stops the rollout and rolls the ring back automatically.
- The fleet status answers the inventory question ("which endpoint runs which version, since when") for a real fleet in the k3s deployment.
- A mid-rollout spec change is demonstrated: the new spec wins, the abandoned rollout is recorded in status/events.
- The operator runs under Argo CD; CRD installation order is documented and works on a fresh install.
- A controller outage is demonstrated: with the operator down, existing fleets keep serving and no rollout progresses; on restart, the operator reconciles to the spec without manual intervention.

## CV framing (draft, finalize only from measured results)

"Agent Fleet Operator (side project, Go/Kubernetes) — a controller-runtime operator reconciling AgentFleet custom resources: ring-based progressive rollouts with health gates and automatic rollback, per-endpoint status as the deployment inventory, tested with envtest and end to end."

Rules: no "POC" wording in any user-visible name or doc title inside the project; side-project labeling stays honest; the builder reports final results only, with the evidence above.

## What this deliberately does NOT cover

- The WP6 release system itself — policy lives in the control plane; this operator is the executor, and the design does not claim the whole release platform.
- Replacing Argo CD — GitOps still delivers the workloads; the operator manages the rollout of what Argo CD delivers, it does not replace the delivery mechanism.
- Multi-cluster fleets — one cluster per operator instance; multi-cluster is a different project.
- The validating webhook in v1 — phase 2, stated above, not silently dropped.
