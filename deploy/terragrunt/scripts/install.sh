#!/usr/bin/env bash
# One-command check for the AWS install.
# Runs the offline validation and then stops. It does not apply, and it does
# not try to obtain AWS credentials. Apply waits for an AWS login (WP1b).
set -euo pipefail

root=$(cd "$(dirname "$0")/../../.." && pwd)
bash "$root/deploy/terragrunt/scripts/check.sh"

cat <<'EOF'
aws_apply=skipped
reason=This environment must not obtain AWS credentials. Apply is the WP1b gate and waits for an AWS login.
next=After logging in, set TG_STATE_BUCKET, TG_STATE_LOCK_TABLE, and TG_STATE_REGION. Apply deploy/terragrunt/bootstrap with a local state file you keep out of git. Then run terragrunt plan from deploy/terragrunt/live/dev or live/prod. Do not pass --backend-bootstrap. The messaging unit is in the plan and is not applied here. The EKS unit creates the cluster only with TG_EKS_ENABLED=true (see deploy/eks-live/BUILD-REPORT.md).
EOF
