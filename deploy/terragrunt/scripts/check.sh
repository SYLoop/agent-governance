#!/usr/bin/env bash
# Offline checks for the Terragrunt install.
# Does not call AWS, does not read credentials, and does not apply.
set -euo pipefail

root=$(cd "$(dirname "$0")/../../.." && pwd)
tg="$root/deploy/terragrunt"
cd "$tg"

unset AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY AWS_SESSION_TOKEN AWS_PROFILE \
  AWS_DEFAULT_PROFILE AWS_WEB_IDENTITY_TOKEN_FILE AWS_ROLE_ARN \
  AWS_CONTAINER_CREDENTIALS_FULL_URI AWS_SHARED_CREDENTIALS_FILE
export AWS_EC2_METADATA_DISABLED=true
export TF_IN_AUTOMATION=1
export TF_PLUGIN_CACHE_DIR="${TF_PLUGIN_CACHE_DIR:-${HOME}/.cache/agent-governance/tf-plugins}"
mkdir -p "$TF_PLUGIN_CACHE_DIR"
export TG_NON_INTERACTIVE=1

for bin in terragrunt tofu tflint trivy helm; do
  if ! command -v "$bin" >/dev/null 2>&1; then
    echo "$bin is not on PATH. Run deploy/terragrunt/scripts/install-tools.sh." >&2
    exit 1
  fi
done

echo "== terragrunt hcl format --check"
echo "Terragrunt $(terragrunt --version) has no hclfmt subcommand. hcl format --check is that check."
terragrunt hcl format --check --working-dir "$tg"

echo "== tofu fmt -check"
tofu fmt -check -recursive "$tg"

echo "== no account ids"
if grep -R -n -E '(^|[^0-9])[0-9]{12}([^0-9]|$)' \
  --include='*.tf' --include='*.hcl' --include='*.md' --include='*.tftest.hcl' \
  --exclude='.terraform.lock.hcl' \
  --exclude-dir=.terraform \
  --exclude-dir=.terragrunt-cache \
  "$tg"; then
  echo "12-digit account ids are not allowed in deploy/terragrunt" >&2
  exit 1
fi

echo "== eks public API is never open to the internet"
if grep -R -n -E '0\.0\.0\.0/0' "$tg/live" | grep -i eks; then
  echo "EKS public endpoint CIDRs must not include 0.0.0.0/0" >&2
  exit 1
fi

echo "== messaging creates the fan-out"
for kind in aws_sns_topic aws_sqs_queue aws_sqs_queue_redrive_policy aws_iam_policy; do
  if ! grep -R -q -E "resource[[:space:]]+\"${kind}\"" "$tg/modules/messaging"; then
    echo "modules/messaging is missing ${kind}" >&2
    exit 1
  fi
done

echo "== dev and prod units match"
diff -rq "$tg/live/dev" "$tg/live/prod" --exclude env.hcl

echo "== tofu init, validate, test"
for dir in "$tg"/modules/*; do
  name=$(basename "$dir")
  echo "-- $name"
  (
    cd "$dir"
    tofu init -backend=false -input=false -lockfile=readonly -no-color
    tofu validate -no-color
    tofu test -no-color
  )
done

echo "== tflint"
tflint --init --config "$tg/.tflint.hcl"
tflint --recursive --config "$tg/.tflint.hcl" --minimum-failure-severity=error

echo "== trivy config (LOW and MEDIUM do not fail)"
trivy config \
  --severity LOW,MEDIUM \
  --exit-code 0 \
  --skip-version-check \
  --skip-dirs '**/.terraform' \
  --skip-dirs '**/.terragrunt-cache' \
  "$tg"

echo "== trivy config (HIGH and CRITICAL fail the job)"
trivy config \
  --severity HIGH,CRITICAL \
  --exit-code 1 \
  --skip-version-check \
  --skip-dirs '**/.terraform' \
  --skip-dirs '**/.terragrunt-cache' \
  "$tg"

echo "== helm interface"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
pg=$(openssl rand -hex 16)
app=$(openssl rand -hex 16)
redis=$(openssl rand -hex 16)
grafana=$(openssl rand -hex 16)

if helm template agent-governance "$root/deploy/helm/agent-governance" >/dev/null 2>"$work/helm-default.err"; then
  echo "helm template without passwords must fail" >&2
  exit 1
fi

helm template agent-governance "$root/deploy/helm/agent-governance" \
  --set postgres.password="$pg" \
  --set postgres.appPassword="$app" \
  --set redis.password="$redis" \
  --set otel.grafana.adminPassword="$grafana" \
  >"$work/in-cluster.yaml"
grep -q 'name: agent-governance-postgres' "$work/in-cluster.yaml"
grep -q 'sslmode=disable' "$work/in-cluster.yaml"

helm template agent-governance "$root/deploy/helm/agent-governance" \
  --set postgres.password="$pg" \
  --set postgres.appPassword="$app" \
  --set redis.password="$redis" \
  --set otel.grafana.adminPassword="$grafana" \
  --set postgres.external.enabled=true \
  --set postgres.external.host=db.mock.internal \
  --set postgres.external.sslmode=require \
  --set redis.external.enabled=true \
  --set redis.external.host=redis.mock.internal \
  >"$work/external.yaml"
grep -q 'db.mock.internal' "$work/external.yaml"
grep -q 'sslmode=require' "$work/external.yaml"
if grep -q 'name: agent-governance-postgres' "$work/external.yaml"; then
  echo "external postgres still rendered an in-cluster database" >&2
  exit 1
fi
if grep -q 'name: agent-governance-redis' "$work/external.yaml"; then
  echo "external redis still rendered an in-cluster cache" >&2
  exit 1
fi
grep -q 'name: agent-governance-nats' "$work/external.yaml"
grep -q 'store_dir: /data/jetstream' "$work/external.yaml"
grep -q 'AGENT_EVENTS' "$work/external.yaml"
grep -q 'AGENT_EVENTS_DLQ' "$work/external.yaml"
grep -q 'max_deliver' "$work/external.yaml"
grep -q 'name: agent-governance-otel' "$work/external.yaml"
grep -q 'store_dir: /data/jetstream' "$work/in-cluster.yaml"
grep -q 'name: agent-governance-otel' "$work/in-cluster.yaml"

helm template agent-governance "$root/deploy/helm/agent-governance" \
  --set postgres.existingSecret=ag-test-db \
  --set postgres.external.enabled=true \
  --set postgres.external.host=db.mock.internal \
  --set redis.external.enabled=true \
  --set redis.external.host=redis.mock.internal \
  >"$work/existing.yaml"
grep -q 'name: ag-test-db' "$work/existing.yaml"
if grep -q 'kind: Secret' "$work/existing.yaml"; then
  echo "existingSecret still rendered a Secret" >&2
  exit 1
fi

echo "SKIP terragrunt run --all plan"
echo "reason: a live plan reads the S3 backend and the AWS API. This environment has no AWS credentials and must not obtain any. tofu test runs plan against mock_provider aws."
