#!/usr/bin/env bash
# Installs pinned, checksum-verified Apollo Router, Rover, and Rover's
# supergraph plugin into FED_BIN (default federation/.bin) and ~/.rover/bin.
# No root and no Apollo account needed.
set -euo pipefail

here=$(cd "$(dirname "$0")/.." && pwd)
bin=${FED_BIN:-$here/.bin}
mkdir -p "$bin" "$HOME/.rover/bin"

ROUTER_VERSION=v2.5.0
ROUTER_SHA256=bbf00d32f4be6b89c37b016c8f157f8acad654515d85c1ed559376ccb91a1eb2
ROVER_VERSION=v1.1.0
ROVER_SHA256=1857bb8370e9de6f24295bded60f678864ab3b2a168ead494a149c97e4dba068
SUPERGRAPH_VERSION=v2.11.0
SUPERGRAPH_SHA256=0400a544cafed895f24e800d6ea5729dac294611532e9ae7faec2677ecee1188

fetch() { # url sha256 dest-dir
	local tmp
	tmp=$(mktemp -d)
	curl -sSfL --retry 3 -o "$tmp/a.tgz" "$1"
	echo "$2  $tmp/a.tgz" | sha256sum -c --quiet -
	tar -xzf "$tmp/a.tgz" -C "$tmp"
	cp "$tmp"/dist/* "$3"/ 2>/dev/null || true
	rm -rf "$tmp"
}

if [[ ! -x "$bin/router" ]] || [[ "$("$bin/router" --version)" != "${ROUTER_VERSION#v}" ]]; then
	fetch "https://github.com/apollographql/router/releases/download/$ROUTER_VERSION/router-$ROUTER_VERSION-x86_64-unknown-linux-gnu.tar.gz" "$ROUTER_SHA256" "$bin"
fi
if [[ ! -x "$bin/rover" ]]; then
	fetch "https://github.com/apollographql/rover/releases/download/$ROVER_VERSION/rover-$ROVER_VERSION-x86_64-unknown-linux-gnu.tar.gz" "$ROVER_SHA256" "$bin"
fi
plugin="$HOME/.rover/bin/supergraph-$SUPERGRAPH_VERSION"
if [[ ! -x "$plugin" ]]; then
	tmp=$(mktemp -d)
	fetch "https://rover.apollo.dev/tar/supergraph/x86_64-unknown-linux-gnu/$SUPERGRAPH_VERSION" "$SUPERGRAPH_SHA256" "$tmp"
	mv "$tmp/supergraph" "$plugin"
	rm -rf "$tmp"
fi
rm -f "$bin"/LICENSE "$bin"/README.md "$bin"/licenses.html
"$bin/router" --version
"$bin/rover" --version
