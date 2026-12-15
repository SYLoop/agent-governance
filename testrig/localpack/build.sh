#!/usr/bin/env bash
# Build the rig image and a static agov binary into ./out (gitignored).
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
mkdir -p "$here/out"
docker build -q -t agov-harness-rig:local "$here" >/dev/null
docker run --rm -v "$repo":/src:ro -v agov-gomod:/go/pkg/mod -v agov-gocache:/root/.cache/go-build \
  -v "$here/out":/out -e CGO_ENABLED=0 -e GOFLAGS=-buildvcs=false golang:1.27 \
  bash -c 'cp -a /src /w && cd /w/endpoint/agent && go build -o /out/agov ./cmd/agov && chmod 755 /out/agov'
echo "built agov-harness-rig:local and $here/out/agov"
