#!/usr/bin/env bash
# Writes an SPDX SBOM and fails on high or critical findings.
# Grype: --fail-on high (high and critical).
# govulncheck: any reachable vulnerability (non-zero exit).
# npm audit: --audit-level=high (high and critical).
# Moderate, low, and negligible findings do not fail this script.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
out=${SUPPLY_CHAIN_OUT:-$root/.supply-chain}
mkdir -p "$out"

syft dir:. -o "spdx-json=$out/sbom.spdx.json" --exclude './.git/**'
grype "sbom:$out/sbom.spdx.json" --fail-on high

go install golang.org/x/vuln/cmd/govulncheck@v1.10.0
export PATH="$(go env GOPATH)/bin:${PATH}"
for dir in $(go list -m -f '{{.Dir}}'); do
	echo "govulncheck $dir"
	(cd "$dir" && GOWORK=off govulncheck ./...)
done

npm audit --audit-level=high --prefix console/e2e
npm audit --audit-level=high --prefix acceptance/console
