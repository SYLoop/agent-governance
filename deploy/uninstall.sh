#!/usr/bin/env bash
# Removes the control plane containers, volumes, and the local secret directory.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
local_dir="$root/deploy/.local"
# Compose needs a value on the way down; a compose.env from an older install has none.
export GRAFANA_ADMIN_PASSWORD="${GRAFANA_ADMIN_PASSWORD:-unused}"
compose=(docker compose -f "$root/deploy/compose.yaml")
if [[ -f "$local_dir/compose.env" ]]; then
	compose=(docker compose --env-file "$local_dir/compose.env" -f "$root/deploy/compose.yaml")
else
	# Compose still interpolates the file on the way down. These values are
	# not a database password anyone keeps; they are generated when unset.
	rand() { openssl rand -hex 16; }
	export POSTGRES_PASSWORD="${POSTGRES_PASSWORD:-$(rand)}"
	export GOVERNANCE_APP_PASSWORD="${GOVERNANCE_APP_PASSWORD:-$(rand)}"
	export REDIS_PASSWORD="${REDIS_PASSWORD:-$(rand)}"
	export CONSOLE_BOOTSTRAP_PASSWORD="${CONSOLE_BOOTSTRAP_PASSWORD:-$(rand)}"
fi

if docker compose version >/dev/null 2>&1; then
	"${compose[@]}" --profile split-workers down -v --remove-orphans
fi
rm -rf "$local_dir"
echo "Control plane uninstalled. Endpoint state on developer machines is removed with deploy/uninstall-endpoint.sh."
