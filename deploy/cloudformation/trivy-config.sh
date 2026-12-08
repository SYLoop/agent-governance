#!/usr/bin/env bash
# Config scan of the CloudFormation template. Trivy 0.77.0 is the pin in
# deploy/terragrunt/scripts/install-tools.sh. HIGH and CRITICAL fail.
set -euo pipefail

root=$(cd "$(dirname "$0")" && pwd)
if ! command -v trivy >/dev/null 2>&1; then
	echo "trivy is not on PATH" >&2
	exit 1
fi
ver=$(trivy --version | awk '/^Version:/{print $2; exit}')
if [[ "$ver" != "0.77.0" ]]; then
	echo "trivy ${ver:-missing} is not the pinned 0.77.0" >&2
	exit 1
fi

echo "trivy ${ver}"
trivy config \
	--severity HIGH,CRITICAL \
	--exit-code 1 \
	--skip-version-check \
	"$root/control-plane.yaml"
