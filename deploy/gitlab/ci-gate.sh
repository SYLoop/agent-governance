#!/bin/sh
# Fails unless every required job status file says success.
# GitHub ci-gate reads needs.<job>.result. GitLab jobs write
# $CI_JOB_STATUS to ci-status/<job>.txt. success is the only pass.
set -eu

dir=${1:-ci-status}
jobs="format lint unit-tests integration-tests install-e2e e2e live-rig perf-smoke user-journeys secret-scan supply-chain gitguardian iac"
out=""
fail=0
for job in $jobs; do
	file="$dir/$job.txt"
	status=""
	if [ -f "$file" ]; then
		IFS= read -r status <"$file" || true
	fi
	if [ -z "$status" ]; then
		status=missing
	fi
	if [ -n "$out" ]; then
		out="$out "
	fi
	out="${out}${job}=${status}"
	if [ "$status" != "success" ]; then
		fail=1
	fi
done
printf '%s\n' "$out"
if [ "$fail" != 0 ]; then
	exit 1
fi
