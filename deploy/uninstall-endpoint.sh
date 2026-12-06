#!/usr/bin/env bash
# Stops the endpoint agent and deletes its certificate state.
set -euo pipefail

state_dir="${STATE_DIR:-${HOME}/.agent-governance}"
while [[ $# -gt 0 ]]; do
	case "$1" in
	--state-dir) state_dir=$2; shift 2 ;;
	*) echo "unknown argument: $1" >&2; exit 2 ;;
	esac
done

if [[ -f "$state_dir/agent.pid" ]]; then
	pid=$(cat "$state_dir/agent.pid" || true)
	if [[ -n "${pid}" ]] && kill -0 "$pid" 2>/dev/null; then
		kill "$pid" || true
	fi
fi
rm -rf "$state_dir"
echo "Removed endpoint state $state_dir"
