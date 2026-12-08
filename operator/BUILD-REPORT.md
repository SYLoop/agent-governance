# BUILD-REPORT

Package: operator
Component: AgentFleet controller
Date: 2026-12-08
Commit: implementation `2e7f4cd` on branch `cursor/k8s-agent-fleet-operator-b72e`. This report is the following commit.

## What was built

A controller-runtime operator in `operator/` that reconciles `AgentFleet` and creates `AgentEndpoint` objects plus one Deployment per endpoint. Ring membership, the heartbeat window, and rollback are calls into `ops/rollout`. The operator applies the resulting version to workloads and writes status conditions `Available`, `Progressing`, and `Degraded`.

`spec.policyURL` is a GET of the control-plane policy document. A failed GET sets `Degraded` / `ControlPlaneUnavailable` and does not change Deployments. An empty URL uses the policy fields on the spec, which the control plane writes.

CRDs are in `operator/config/crd/bases`. RBAC is a namespace Role in `agent-fleet-system`. `operator/config/install.sh` applies CRDs before the manager. `operator/config/argocd/application.yaml` points Argo CD at `operator/config`, and the CRD kustomization sets sync wave `-1`. `operator/RUNBOOK.md` covers a stuck rollout, manual ring edits, CRD upgrade, and operator outage.

The validating webhook is not in this version. The design lists it as phase 2.

## Commands

Working directory `/agent/repos/agent-governance` unless noted. Toolchain `go version go1.27.4 linux/amd64`. golangci-lint `2.15.0`.

```sh
make fmt-check
```

```sh
cd operator && golangci-lint run --build-tags integration ./...
```

```sh
cd operator && GOWORK=off govulncheck ./...
```

```sh
grype dir:operator --fail-on high
```

```sh
cd operator && go test ./... -count=1 -timeout 20m -v
```

`make test` from the repo root was run earlier on this tree before `github.com/klauspost/compress` was bumped to v1.20.5. That run exited 0. The verbose `go test` above is the run on the final module.

## Test results

`make fmt-check` exited 0 and printed nothing.

`golangci-lint run --build-tags integration ./...` printed `0 issues.`

`GOWORK=off govulncheck ./...` printed `No vulnerabilities found.`

`grype dir:operator --fail-on high` printed `No vulnerabilities found`. An earlier scan of the same module failed on `github.com/klauspost/compress v1.20.1` (`GO-2026-6865`, High, fixed in 1.20.2). The module now requires v1.20.5, matching the other modules, and the rescan was clean.

`go test ./... -count=1 -timeout 20m -v` in `operator/` exited 0. Package lines:

```text
ok  	github.com/yansigit/agent-governance/operator/internal/controller	8.304s
ok  	github.com/yansigit/agent-governance/operator/internal/inventory	0.002s
ok  	github.com/yansigit/agent-governance/operator/internal/manifest	0.003s
ok  	github.com/yansigit/agent-governance/operator/internal/policy	0.007s
```

## Evidence

Controller tests from that same `go test -v` run:

```text
--- PASS: TestFleetConvergesRingByRing (2.87s)
--- PASS: TestFailedHealthRollsBackAndStops (0.38s)
--- PASS: TestPauseHoldsTheNextRing (0.51s)
--- PASS: TestMidRolloutSpecChangeRecordsAbandon (0.29s)
--- PASS: TestControllerOutageKeepsWorkloadsUntilReconcile (0.30s)
--- PASS: TestControlPlaneReadFailureLeavesWorkloads (0.22s)
--- PASS: TestPodHeartbeatIsObserved (0.14s)
--- PASS: TestDrainOnDelete (0.29s)
```

Policy tests from the same run:

```text
--- PASS: TestOneRingMatchesControlPlane (0.00s)
--- PASS: TestRingsPromoteInControlPlaneOrder (0.00s)
--- PASS: TestFailedHealthRollsBackAndStops (0.00s)
--- PASS: TestPauseHoldsTheNextRing (0.00s)
--- PASS: TestMidRolloutSpecChangeRecordsAbandon (0.00s)
--- PASS: TestMissingHeartbeatDoesNotDeploy (0.00s)
--- PASS: TestReadPolicyFromControlPlane (0.00s)
--- PASS: TestReadPolicyUnavailable (0.00s)
```

## Acceptance criteria

| Criterion | Result | Command and output |
|---|---|---|
| envtest: create a fleet and endpoints converge; a version bump rolls out ring by ring; a failed health gate stops the rollout and rolls the ring back | verified | `cd operator && go test ./internal/controller/ -count=1 -timeout 20m -v` (included in the `./...` run above). `TestFleetConvergesRingByRing` PASS 2.87s. `TestPauseHoldsTheNextRing` PASS 0.51s. `TestFailedHealthRollsBackAndStops` PASS 0.38s. |
| Fleet status answers which endpoint runs which version, since when, for a real fleet in the k3s deployment | not run on k3s | `docker`, `kind`, `k3d`, and `k3s` were not installed (`command -v` printed `not installed` for each). Envtest does check the same status fields: `TestFleetConvergesRingByRing` asserts every endpoint version `1.1.0`, release `6b.1`, and a non-nil since, and `inventory.Format` contains `rig-01`, `1.1.0`, `6b.1`, and `2026-12-08T01:00:00Z`. That is not a k3s cluster. |
| A mid-rollout spec change: the new spec wins and the abandoned rollout is recorded in status/events | verified | `TestMidRolloutSpecChangeRecordsAbandon` PASS 0.29s in the envtest run above. |
| The operator runs under Argo CD; CRD installation order is documented and works on a fresh install | not run on a cluster | Argo CD was not installed. `TestCRDsInstallBeforeTheManager` PASS 0.00s checks `install.sh`, `config/kustomization.yaml`, sync wave `-1`, and `config/argocd/application.yaml`. `operator/RUNBOOK.md` documents the order. No `kubectl apply` against a cluster was run. |
| With the operator down, existing fleets keep serving and no rollout progresses; on restart it reconciles to the spec | verified in envtest, not as a killed process on k3s | `TestControllerOutageKeepsWorkloadsUntilReconcile` PASS 0.30s. The test updates the spec without calling `Reconcile`, asserts Deployment versions stay put, then calls `Reconcile` and asserts the new spec is adopted. Pods are not running, so "keep serving" is the Deployment object remaining. A process kill on k3s was not run. |

## Honest negatives

- No kind, k3d, or k3s cluster was started. A cluster e2e was not added to CI. The unit-tests job runs `make test`, which includes this module's envtest, and a kind job would be a separate gate.
- Argo CD was not installed and the image was not built. `operator/Dockerfile` was not passed to `docker build`.
- The validating webhook from the design's phase 2 was not built.
- `make test` on the final `go.sum` (after the compress bump) was not re-run for every other module. The root `make test` before that bump exited 0. The operator module was retested after the bump, as quoted above.
- CI on the pull request had not been recorded when this file was written.

## Out of scope

The WP6 release system, replacing Argo CD, multi-cluster fleets, and the validating webhook. `cv.md` was not edited. No Zephyr code was touched.
