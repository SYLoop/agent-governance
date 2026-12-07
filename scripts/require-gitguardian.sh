#!/usr/bin/env bash
# Requires the GitGuardian Security Checks conclusion to be success when that
# check exists. Pull requests fail if it never reports. Pushes to main do not
# fail when the app creates no check, because it does not report on that event;
# secret-scan is the push gate.
set -euo pipefail

: "${GH_TOKEN:?GH_TOKEN is required}"
: "${GITHUB_REPOSITORY:?GITHUB_REPOSITORY is required}"
: "${EVENT_NAME:?EVENT_NAME is required}"
: "${HEAD_SHA:?HEAD_SHA is required}"
merge=${MERGE_SHA:-$HEAD_SHA}

check_runs() {
	local sha=$1
	gh api --paginate "repos/${GITHUB_REPOSITORY}/commits/${sha}/check-runs" \
		--jq '.check_runs[] | select(.name=="GitGuardian Security Checks") | [.status, (.conclusion // "")] | @tsv'
}

deadline=$((SECONDS + 240))
while (( SECONDS < deadline )); do
	bad=0
	good=0
	pending=0
	saw=0
	lines=""
	if ! lines=$(check_runs "$HEAD_SHA"); then
		echo "cannot read check runs for ${HEAD_SHA}" >&2
		exit 1
	fi
	if [[ "$merge" != "$HEAD_SHA" ]]; then
		more=""
		if ! more=$(check_runs "$merge"); then
			echo "cannot read check runs for ${merge}" >&2
			exit 1
		fi
		lines="${lines}"$'\n'"${more}"
	fi
	while IFS=$'\t' read -r status conclusion; do
		[[ -z "${status}" ]] && continue
		saw=1
		case "$conclusion" in
		success) good=1 ;;
		failure | cancelled | timed_out | action_required | neutral | skipped | stale)
			echo "GitGuardian Security Checks conclusion=${conclusion} status=${status}" >&2
			bad=1
			;;
		"")
			if [[ "$status" == "completed" ]]; then
				echo "GitGuardian Security Checks completed without success" >&2
				bad=1
			else
				pending=1
			fi
			;;
		*)
			echo "GitGuardian Security Checks conclusion=${conclusion}" >&2
			bad=1
			;;
		esac
	done <<<"$lines"
	if [[ "$bad" == 1 ]]; then
		exit 1
	fi
	if [[ "$good" == 1 && "$pending" == 0 ]]; then
		echo "GitGuardian Security Checks success"
		exit 0
	fi
	if [[ "$EVENT_NAME" != "pull_request" && "$saw" == 0 && "$SECONDS" -ge 45 ]]; then
		echo "GitGuardian did not report on ${EVENT_NAME} for ${HEAD_SHA}. secret-scan is the push gate."
		exit 0
	fi
	sleep 10
done
if [[ "$EVENT_NAME" == "pull_request" ]]; then
	echo "GitGuardian Security Checks did not succeed on ${HEAD_SHA}" >&2
	exit 1
fi
echo "GitGuardian did not report on ${EVENT_NAME} for ${HEAD_SHA}. secret-scan is the push gate."
exit 0
