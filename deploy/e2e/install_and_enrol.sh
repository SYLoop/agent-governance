#!/usr/bin/env bash
# Builds images, installs the control plane from an empty volume, enrols an
# endpoint agent, and checks reuse, rotation, and revocation.
# Prints install_enrol_seconds for the wall clock of install plus enrolment.
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
cd "$root"
local_dir="$root/deploy/.local"
state="$local_dir/endpoint"

if ! command -v helm >/dev/null 2>&1; then
	ver=v3.16.4
	curl -fsSL -o /tmp/helm.tgz "https://get.helm.sh/helm-${ver}-linux-amd64.tar.gz"
	tar -C /tmp -xzf /tmp/helm.tgz
	install_dir="${HOME}/.local/bin"
	mkdir -p "$install_dir"
	mv /tmp/linux-amd64/helm "$install_dir/helm"
	export PATH="$install_dir:$PATH"
fi

# Passwords exist only for this process. Do not write them into the tree.
rand() { openssl rand -hex 16; }
pg_password=$(rand)
app_password=$(rand)
redis_password=$(rand)
grafana_password=$(rand)

echo "Rendering the Helm chart"
helm template agent-governance deploy/helm/agent-governance \
	--set postgres.password="$pg_password" \
	--set postgres.appPassword="$app_password" \
	--set redis.password="$redis_password" \
	--set otel.grafana.adminPassword="$grafana_password" \
	>/tmp/agent-governance-helm.yaml
helm lint deploy/helm/agent-governance \
	--set postgres.password="$pg_password" \
	--set postgres.appPassword="$app_password" \
	--set redis.password="$redis_password" \
	--set otel.grafana.adminPassword="$grafana_password"

"$root/deploy/uninstall.sh" >/dev/null 2>&1 || true

start=$(date +%s.%N)
"$root/deploy/install.sh"
# shellcheck disable=SC1091
source "$local_dir/enrol.env"
"$root/deploy/install-endpoint.sh" \
	--url "$GATEWAY_URL" \
	--token "$TOKEN" \
	--ca-file "$CA_FILE" \
	--state-dir "$state"
end=$(date +%s.%N)
seconds=$(python3 -c "print(f'{$end - $start:.3f}')")
echo "install_enrol_seconds=${seconds}"
mkdir -p "$local_dir"
printf '%s\n' "$seconds" >"$local_dir/install_enrol_seconds"

echo "Building the optional worker slot image"
POSTGRES_PASSWORD=$(rand) GOVERNANCE_APP_PASSWORD=$(rand) REDIS_PASSWORD=$(rand) CONSOLE_BOOTSTRAP_PASSWORD=$(rand) GRAFANA_ADMIN_PASSWORD=$(rand) \
	docker compose -f "$root/deploy/compose.yaml" --profile split-workers build policy audit

bin="$state/bin/endpoint-agent"
reuse="$local_dir/reuse-state"
if "$bin" enrol --url "$GATEWAY_URL" --token "$TOKEN" --ca-file "$CA_FILE" --state-dir "$reuse"; then
	echo "reused enrolment token was accepted" >&2
	exit 1
fi
rm -rf "$reuse"

cp "$state/cert.pem" "$local_dir/old-cert.pem"
cp "$state/key.pem" "$local_dir/old-key.pem"
"$bin" rotate --state-dir "$state"
if curl --fail --silent --show-error --cacert "$state/ca.crt" \
	--cert "$local_dir/old-cert.pem" --key "$local_dir/old-key.pem" \
	-X POST "$GATEWAY_URL/v1/heartbeat" >/dev/null; then
	echo "rotated certificate was still accepted" >&2
	exit 1
fi
"$bin" heartbeat --state-dir "$state" >/dev/null

serial=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["serial"])' "$state/endpoint.json")
curl -fsS -X POST "$API_URL/v1/tenants/${TENANT_ID}/certificates/${serial}/revoke" \
	-H "X-Tenant-ID: ${TENANT_ID}" \
	-H "X-Actor: e2e" \
	-H 'Content-Type: application/json' \
	-d '{}' >/dev/null
if "$bin" heartbeat --state-dir "$state" >/dev/null; then
	echo "revoked certificate was still accepted" >&2
	exit 1
fi

echo "enrolment checks passed"
"$root/deploy/uninstall.sh"
"$root/deploy/uninstall-endpoint.sh" --state-dir "$state"
echo "install_enrol_seconds=${seconds}"
