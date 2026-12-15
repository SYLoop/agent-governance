# Frozen work (labs)

Status: 2026-12-15. The project was re-scoped to a local-first endpoint pack, then a thin single-tenant
team server ([`docs/plan-local-first.md`](../docs/plan-local-first.md)). The directories below are out of
that scope. They are **frozen**: kept in place for history and so existing builds and CI keep working, but
not maintained, not part of the product, and not evidence for any product claim.

They were not moved under `labs/` because their Go modules are listed in `go.work`, and CI jobs and tests
refer to their paths; moving them would rewrite history for no product gain. Each one carries a
`FROZEN.md` that points back here.

| Path | What it is | Why it is out of scope |
|---|---|---|
| `deploy/terragrunt/` | Terragrunt/OpenTofu modules for a customer AWS install; EKS module is a stub | Multi-tenant self-host on EKS is not the wedge |
| `deploy/helm/` | Helm chart for the control plane (rendered and linted, never installed) | Helm-first install is out of scope; Phase 2 starts from Compose |
| `deploy/cloudformation/` | Offline CloudFormation path | Same as Terragrunt |
| `deploy/gitlab/` and `.gitlab-ci.yml` | GitLab CI parity and mirror runbook | Not a product criterion |
| `deploy/ephemeral/`, `deploy/gameday/` | Ephemeral environments, game-day exercise | Operations practice, not product |
| `ops/` (`datastore`, `dora`, `release`, `rollout`) | Postgres performance lab, DORA metrics, release ledger, staged rollout | Platform-engineering exercises |
| `operator/` | Kubernetes AgentFleet operator | Out of scope |
| `federation/` | GraphQL federation gateway and subgraphs | Out of scope |
| `auth/` | Auth0 bearer auth and Universal Login | SSO is out of scope for now |
| `services/messaging/` | NATS messaging | Phase 2 uses PostgreSQL only; NATS optional |
| `acceptance/perf/` | Loopback load generator | Its numbers are component measurements; the 1,000/10k-connection narrative is dropped |

Bazel: no Bazel build exists on `main`; nothing to freeze.

Still in scope: `endpoint/agent` (the local pack), `contracts/`, `services/{api,audit,policy,spend,store,gateway}`
and `console/` (Phase 2, single-tenant), `observability/` (used by the hook), `testrig/` (live harness runs),
`acceptance/journeys/` (to be replaced by the Phase 3 acceptance script).
