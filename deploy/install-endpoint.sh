#!/usr/bin/env bash
# Enrols this machine with a one-time token, writes the client certificate, and
# reports whether policy blocks and the kill switch work here. It sets up neither.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
url=""
token=""
ca_file=""
state_dir="${STATE_DIR:-}"
run_agent=0

while [[ $# -gt 0 ]]; do
	case "$1" in
	--url) url=$2; shift 2 ;;
	--token) token=$2; shift 2 ;;
	--ca-file) ca_file=$2; shift 2 ;;
	--state-dir) state_dir=$2; shift 2 ;;
	--run) run_agent=1; shift ;;
	*) echo "unknown argument: $1" >&2; exit 2 ;;
	esac
done

if [[ -z "$url" || -z "$token" || -z "$ca_file" ]]; then
	echo "usage: install-endpoint.sh --url https://host:8443 --token agtok_... --ca-file ca.crt [--state-dir DIR] [--run]" >&2
	exit 2
fi
if [[ ! -f "$ca_file" ]]; then
	echo "CA file not found: $ca_file" >&2
	exit 1
fi
if [[ -z "$state_dir" ]]; then
	state_dir="${HOME}/.agent-governance"
fi
if ! command -v go >/dev/null 2>&1; then
	echo "go is required to build the endpoint agent" >&2
	exit 1
fi

mkdir -p "$state_dir/bin"
chmod 700 "$state_dir"
(
	cd "$root"
	go build -o "$state_dir/bin/endpoint-agent" ./endpoint/agent/cmd/endpoint-agent
)
chmod 755 "$state_dir/bin/endpoint-agent"

"$state_dir/bin/endpoint-agent" enrol \
	--url "$url" \
	--token "$token" \
	--ca-file "$ca_file" \
	--state-dir "$state_dir"

if [[ "$run_agent" == 1 ]]; then
	if [[ -f "$state_dir/agent.pid" ]]; then
		old=$(cat "$state_dir/agent.pid" || true)
		if [[ -n "$old" ]] && kill -0 "$old" 2>/dev/null; then
			kill "$old" || true
		fi
	fi
	nohup "$state_dir/bin/endpoint-agent" run --state-dir "$state_dir" >>"$state_dir/agent.log" 2>&1 &
	echo $! >"$state_dir/agent.pid"
	echo "endpoint agent running pid $(cat "$state_dir/agent.pid")"
fi

echo "Checking that a policy block works on this machine"
if ! "$state_dir/bin/endpoint-agent" check --state-dir "$state_dir"; then
	echo "WARNING: enrolled, but NOT protected. Register governance-hook and start the kill poller (docs/quick-start.md), then run:" >&2
	echo "  $state_dir/bin/endpoint-agent check --state-dir $state_dir" >&2
fi

echo "Endpoint state is in $state_dir"
echo "Remove it with: $root/deploy/uninstall-endpoint.sh --state-dir $state_dir"
