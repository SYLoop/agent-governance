#!/usr/bin/env bash
# Restart the control plane from a state directory. The directory contains
# bin/controlplane, api.env, and api.log. api.env is not printed.
set -euo pipefail

state=${1:?state directory required}
if [[ ! -x "$state/bin/controlplane" ]]; then
	echo "missing $state/bin/controlplane" >&2
	exit 1
fi
if [[ ! -f "$state/api.env" ]]; then
	echo "missing api.env" >&2
	exit 1
fi
if [[ -f "$state/api.pid" ]]; then
	old=$(cat "$state/api.pid")
	if kill -0 "$old" 2>/dev/null; then
		kill "$old" 2>/dev/null || true
		wait "$old" 2>/dev/null || true
	fi
fi
set -a
# shellcheck disable=SC1091
source "$state/api.env"
set +a
"$state/bin/controlplane" >>"$state/api.log" 2>&1 &
echo $! >"$state/api.pid"
