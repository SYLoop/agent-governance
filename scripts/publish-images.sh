#!/usr/bin/env bash
# Publishes the four images for SOURCE_SHA. On a version tag it only names the
# images that main published; on main it builds each image once.
set -euo pipefail

owner=$(printf '%s' "$GITHUB_REPOSITORY" | tr '[:upper:]' '[:lower:]')
registry="ghcr.io/${owner}/agent-governance"
images="api gateway console slot"

if [ "$GITHUB_EVENT_NAME" = push ]; then
  # Fails when main never published this commit, so an untested commit gets no version.
  for name in $images; do
    docker buildx imagetools inspect "${registry}/${name}:${SOURCE_SHA}" >/dev/null
  done
  for name in $images; do
    docker buildx imagetools create -t "${registry}/${name}:${GITHUB_REF_NAME}" "${registry}/${name}:${SOURCE_SHA}"
  done
  exit 0
fi

for name in $images; do
  image="${registry}/${name}:${SOURCE_SHA}"
  if docker buildx imagetools inspect "$image" >/dev/null 2>&1; then
    echo "${image} is already published, not building it again"
    continue
  fi
  docker build -f "deploy/images/${name}/Dockerfile" -t "$image" .
  docker push "$image"
done

# A rerun of an old commit must not move latest back.
head=$(gh api "repos/${GITHUB_REPOSITORY}/commits/main" --jq .sha)
if [ "$head" != "$SOURCE_SHA" ]; then
  echo "main is at ${head}, leaving latest alone"
  exit 0
fi
for name in $images; do
  docker buildx imagetools create -t "${registry}/${name}:latest" "${registry}/${name}:${SOURCE_SHA}"
done
