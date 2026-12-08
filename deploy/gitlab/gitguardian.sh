#!/usr/bin/env bash
# Maps a GitLab pipeline onto scripts/require-gitguardian.sh.
# A merge request is a pull_request: a missing GitHub check fails.
# A branch push is a push: a missing check does not fail, and secret-scan
# remains the push gate. GH_TOKEN is a masked CI variable when it is set.
# This script does not print it.
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)

if [[ "${CI_PIPELINE_SOURCE:-}" == "merge_request_event" ]]; then
	export EVENT_NAME=pull_request
else
	export EVENT_NAME=push
fi
export HEAD_SHA="${CI_COMMIT_SHA:?CI_COMMIT_SHA is required}"
export MERGE_SHA="$HEAD_SHA"
export GITHUB_REPOSITORY="${GITHUB_REPOSITORY:-yansigit/agent-governance}"

if [[ -z "${GH_TOKEN:-}" ]]; then
	if [[ "$EVENT_NAME" == "pull_request" ]]; then
		echo "GH_TOKEN is not set. GitLab CI cannot read GitHub check runs." >&2
		echo "GitGuardian Security Checks did not succeed on ${HEAD_SHA}" >&2
		exit 1
	fi
	echo "GitGuardian did not report on ${EVENT_NAME} for ${HEAD_SHA}. secret-scan is the push gate."
	exit 0
fi

if ! command -v gh >/dev/null 2>&1; then
	bash "$root/deploy/gitlab/prelude.sh" gh
fi
bash "$root/scripts/require-gitguardian.sh"
