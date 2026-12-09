#!/usr/bin/env bash
# Composes the supergraph from the subgraph schemas with Rover. Fails on a
# composition error (a schema conflict) and on drift from the committed
# supergraph.graphql. With --write, updates the committed file instead.
set -euo pipefail

here=$(cd "$(dirname "$0")/.." && pwd)
bin=${FED_BIN:-$here/.bin}
export APOLLO_ELV2_LICENSE=accept APOLLO_TELEMETRY_DISABLED=1 APOLLO_ROVER_ALLOW_AUTOMATIC_DOWNLOAD=false
cd "$here"
out=$(mktemp)
trap 'rm -f "$out"' EXIT
if ! "$bin/rover" supergraph compose --config supergraph.yaml --output "$out"; then
	echo "supergraph composition failed: the subgraph schemas conflict" >&2
	exit 1
fi
if [[ "${1:-}" == "--write" ]]; then
	cp "$out" supergraph.graphql
	echo "wrote supergraph.graphql"
	exit 0
fi
if ! diff -u supergraph.graphql "$out"; then
	echo "supergraph.graphql is stale: run federation/scripts/compose.sh --write and commit it" >&2
	exit 1
fi
echo "supergraph composes and matches supergraph.graphql"
