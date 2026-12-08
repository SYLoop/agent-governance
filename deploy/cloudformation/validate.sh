#!/usr/bin/env bash
# Offline check. Does not call AWS and does not read credentials.
set -euo pipefail

unset AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY AWS_SESSION_TOKEN AWS_PROFILE \
  AWS_DEFAULT_PROFILE AWS_WEB_IDENTITY_TOKEN_FILE AWS_ROLE_ARN \
  AWS_CONTAINER_CREDENTIALS_FULL_URI AWS_SHARED_CREDENTIALS_FILE
export AWS_EC2_METADATA_DISABLED=true

root=$(cd "$(dirname "$0")" && pwd)
template="$root/control-plane.yaml"

if grep -n -E 'AKIA[0-9A-Z]{16}|aws_secret_access_key|ASIA[0-9A-Z]{16}' "$template"; then
	echo "template contains a credential-shaped value" >&2
	exit 1
fi

if ! command -v cfn-lint >/dev/null 2>&1; then
	echo "cfn-lint is not on PATH" >&2
	exit 1
fi

echo "cfn-lint $(cfn-lint --version)"
cfn-lint --non-zero-exit-code error "$template"
echo "cfn-lint exit 0"
echo "aws cloudformation validate-template was not run"
echo "stack create, update, drift, and rollback were not run"
