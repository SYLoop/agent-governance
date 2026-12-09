#!/usr/bin/env bash
# Fresh install. CRDs are applied before the operator Deployment.
# Argo CD uses the same order: config/crd carries sync wave -1, and
# config/kustomization.yaml lists crd ahead of the manager.
set -euo pipefail
root=$(cd "$(dirname "$0")" && pwd)
kubectl apply --server-side --force-conflicts -f "$root/crd/bases"
kubectl apply --server-side --force-conflicts -f "$root/namespace.yaml"
kubectl apply --server-side --force-conflicts -f "$root/rbac/service_account.yaml"
kubectl apply --server-side --force-conflicts -f "$root/rbac/role.yaml"
kubectl apply --server-side --force-conflicts -f "$root/rbac/role_binding.yaml"
kubectl apply --server-side --force-conflicts -f "$root/manager/manager.yaml"
