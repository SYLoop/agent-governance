# TEST-REPORT

Package: operator
Component: AgentFleet controller
Date: 2026-12-08
Commit: implementation `2e7f4cd` on branch `cursor/k8s-agent-fleet-operator-b72e`. This report is the following commit.

## Scope

Envtest of the AgentFleet reconcile loop, unit tests of the `ops/rollout` policy adapter, the inventory formatter, and manifest order. Not a k3s, kind, k3d, or Argo CD install.

## Commands

Working directory `/agent/repos/agent-governance/operator` unless noted. `go version go1.27.4 linux/amd64`. golangci-lint 2.15.0.

```sh
cd /agent/repos/agent-governance && make fmt-check
cd operator && golangci-lint run --build-tags integration ./...
cd operator && GOWORK=off govulncheck ./...
grype dir:operator --fail-on high
cd operator && go test ./... -count=1 -timeout 20m -v
```

## Unit tests

`go test ./... -count=1 -timeout 20m -v` exited 0.

Policy package `ok .../internal/policy 0.007s`:

- `TestOneRingMatchesControlPlane` compares one ring's versions to `rollout.Controller.Run`.
- `TestRingsPromoteInControlPlaneOrder` expects deploy sizes 1, then 2, then 5.
- `TestFailedHealthRollsBackAndStops` clears the canary heartbeat and expects no later ring.
- `TestPauseHoldsTheNextRing` keeps the next ring back until the pause elapses.
- `TestMidRolloutSpecChangeRecordsAbandon` records the old version and moves the canary to the new one.
- `TestMissingHeartbeatDoesNotDeploy` leaves the baseline version in place.
- `TestReadPolicyFromControlPlane` and `TestReadPolicyUnavailable` cover the HTTP read.

Inventory `TestFormatAnswersVersionSince` PASS 0.00s, package 0.002s.

Manifest `TestCRDsInstallBeforeTheManager` and `TestRoleIsNamespacedAndLeastPrivilege` PASS 0.00s, package 0.003s.

## Integration tests

Envtest is the integration run. It starts kube-apiserver and etcd (Kubernetes 1.35 assets downloaded by controller-runtime) and loads the CRDs. Package `ok .../internal/controller 8.304s`:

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

No Postgres test was added. `make integration` was not run.

## End-to-end tests

Not run. `docker`, `kind`, `k3d`, and `k3s` were not installed. No Argo CD sync was applied.

## Live tests

Not run. No cluster, no GHCR push, no cloud account.

## User-perspective tests

Not run against a cluster. The envtest exercises the same API a user would: create an AgentFleet, set heartbeats, read status.endpoints, and delete the fleet. `agent-fleet-inventory` was not pointed at a live kubeconfig.

## Performance

No performance claim. The controller package took 8.304s, most of it envtest startup plus `TestFleetConvergesRingByRing` at 2.87s.

## Failures and negatives

An earlier `grype dir:operator --fail-on high` failed:

```text
github.com/klauspost/compress  v1.20.1  1.20.2  go-module  GO-2026-6865  High
```

The require was raised to v1.20.5 and the rescan printed `No vulnerabilities found`.

k3s inventory, Argo CD install, image build, and a killed operator process were not run. The phase 2 validating webhook was not tested because it was not built.

## Evidence

Command output is quoted above from the final `go test -v` run, `make fmt-check` (exit 0, no output), `golangci-lint` (`0 issues.`), `govulncheck` (`No vulnerabilities found.`), and `grype` (`No vulnerabilities found`).
