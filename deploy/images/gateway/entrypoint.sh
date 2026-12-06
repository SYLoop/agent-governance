#!/bin/sh
set -eu
dir="${GATEWAY_STATE_DIR:-/var/lib/agent-governance}"
mkdir -p "$dir"
chown gateway:gateway "$dir"
chmod 755 "$dir"
if command -v setpriv >/dev/null 2>&1; then
	exec setpriv --reuid=gateway --regid=gateway --init-groups --inh-caps -all --ambient-caps -all /usr/local/bin/gateway
fi
exec /usr/local/bin/gateway
