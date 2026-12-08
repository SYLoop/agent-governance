# Agent Fleet operator

The operator reconciles `AgentFleet` resources. Rollout policy (which endpoints are in a ring, whether a heartbeat is inside the health window, and whether that ring rolls back) is decided by `ops/rollout`, the control plane's rollout package. The operator applies that decision to Deployments and `AgentEndpoint` objects. It does not choose ring membership itself.

When `spec.policyURL` is empty, the policy document is `spec.rollout` plus `spec.desiredVersion` and `spec.release`. The control plane writes those fields. When `spec.policyURL` is set, each reconcile GETs that URL and uses the JSON document as the policy. If the GET fails, the operator sets condition `Degraded` with reason `ControlPlaneUnavailable` and does not change workloads.

## Install order

CRDs have to exist before the manager starts its watches. Two install paths use the same order:

1. `operator/config/install.sh` applies `config/crd/bases` first, then the namespace, RBAC, and the manager Deployment.
2. Argo CD Application `operator/config/argocd/application.yaml` points at `operator/config`. `config/kustomization.yaml` lists `crd` before the manager. `config/crd/kustomization.yaml` sets `argocd.argoproj.io/sync-wave: "-1"` so Argo CD applies the CRDs in an earlier wave than the Deployment.

The validating webhook is not in this version. CRD OpenAPI validation covers required fields. Percentages that do not sum to 100 are not rejected here.

The manager watches one namespace (`--namespace`, defaulted from `POD_NAMESPACE` in a real pod). The committed manifests use `agent-fleet-system`. RBAC is a Role in that namespace, not a ClusterRole.

Build the image from the repo root:

```sh
docker build -f operator/Dockerfile -t ghcr.io/yansigit/agent-governance/agent-fleet-operator:latest .
```

## Inventory

Fleet status `endpoints` lists each endpoint id, hostname, version, release, and since. That is the deployment inventory: which endpoint runs which version, since when.

```sh
kubectl get agentfleet -n agent-fleet-system -o jsonpath='{range .items[*]}{.metadata.name}{"\n"}{range .status.endpoints[*]}{.id}{" "}{.version}{" "}{.since}{"\n"}{end}{end}'
```

The inventory command reads the same status:

```sh
agent-fleet-inventory --kubeconfig /path/to/kubeconfig --namespace agent-fleet-system --fleet rig
```

The kubeconfig value is a file path. The command does not take tokens or passwords on the command line.

Endpoint ids are `<fleet name>-01`, `<fleet name>-02`, and so on, in that order. Ring `ids` in the policy use those names.

## Stuck rollout

`status.phase` of `Progressing` and `status.reason` of `health gate waiting` means the control plane refused the next ring because a heartbeat was missing or older than `healthWindow`. Put an RFC3339 timestamp in annotation `fleet.agent-governance.dev/last-heartbeat` on the `AgentEndpoint` (or on a pod labeled with the same fleet and endpoint) and wait for the next reconcile.

`status.phase` of `Degraded` and condition `Degraded` reason `HealthGateFailed` means a ring that had already moved was rolled back. Later rings do not start. The previous version is on the Deployment label `fleet.agent-governance.dev/version`. To try again, change `spec.release` or `spec.desiredVersion`. That records the failed attempt in `status.abandoned` and starts a new rollout. Deleting the fleet is not required.

`status.reason` of `pause between rings` is a hold, not a failure. The next ring starts after `status.holdUntil`.

## Manual ring intervention

Edit the `AgentFleet` spec. The control plane owns `spec.rollout.rings`, `spec.desiredVersion`, and `spec.release`. A change during `Progressing` or `Degraded` abandons the in-flight rollout: `status.abandoned` gains a row and a status event of kind `abandoned`, and the new spec is what the next ring decision uses.

To hold a ring, set `spec.rollout.pauseBetweenRings` to a long duration. To force the health gate to fail, remove `fleet.agent-governance.dev/last-heartbeat` from the endpoints in the current ring.

## CRD upgrade

Apply the CRDs before rolling the manager:

```sh
kubectl apply --server-side --force-conflicts -f operator/config/crd/bases
kubectl apply --server-side --force-conflicts -f operator/config/manager/manager.yaml
```

This version has a single stored version, `v1alpha1`, and no conversion webhook. Confirm `kubectl get crd agentfleets.fleet.agent-governance.dev -o jsonpath='{.status.storedVersions}'` is `["v1alpha1"]` before deleting an old manifest. Do not delete the CRD while fleets exist. Deleting the CRD drops the fleet objects. The Deployments are not deleted by CRD removal because that path skips the finalizer.

## Operator outage

Endpoint Deployments are ordinary workloads. While the operator process is down they keep their last pod template. No reconcile runs, so no ring advances and no rollback runs. On startup the operator reads the fleets and reconciles them to the spec without editing the fleets by hand. A failed policy URL during that reconcile leaves the Deployments as they were and sets `ControlPlaneUnavailable`.
