#!/usr/bin/env bash
# One-command install of the control plane on a machine with Docker.
# Generates local secrets, builds images, starts the stack, and mints a
# one-time enrolment token. Nothing here is committed.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
local_dir="$root/deploy/.local"
compose=(docker compose --env-file "$local_dir/compose.env" -f "$root/deploy/compose.yaml")

if ! docker compose version >/dev/null 2>&1; then
	echo "docker compose v2 is required" >&2
	exit 1
fi
if ! command -v python3 >/dev/null 2>&1; then
	echo "python3 is required" >&2
	exit 1
fi

mkdir -p "$local_dir"
chmod 700 "$local_dir"

hex() {
	python3 -c 'import secrets; print(secrets.token_hex(24))'
}

if [[ ! -f "$local_dir/compose.env" ]]; then
	umask 077
	host=$(hostname -s 2>/dev/null || true)
	dns="localhost,gateway"
	if [[ -n "$host" && "$host" != "localhost" ]]; then
		dns="${dns},${host}"
	fi
	cat >"$local_dir/compose.env" <<EOF
POSTGRES_PASSWORD=$(hex)
GOVERNANCE_APP_PASSWORD=$(hex)
REDIS_PASSWORD=$(hex)
API_PORT=${API_PORT:-8080}
GATEWAY_PORT=${GATEWAY_PORT:-8443}
CONSOLE_PORT=${CONSOLE_PORT:-8088}
CONSOLE_BOOTSTRAP_EMAIL=${CONSOLE_BOOTSTRAP_EMAIL:-admin@localhost}
CONSOLE_BOOTSTRAP_PASSWORD=$(hex)
CONSOLE_BOOTSTRAP_TENANT=${CONSOLE_BOOTSTRAP_TENANT:-local}
GATEWAY_DNS_NAMES=${GATEWAY_DNS_NAMES:-$dns}
GATEWAY_IP_SANS=${GATEWAY_IP_SANS:-}
EOF
	chmod 600 "$local_dir/compose.env"
fi
# Outside the block above so an install from before this password gets one too.
grep -q '^GRAFANA_ADMIN_PASSWORD=' "$local_dir/compose.env" || echo "GRAFANA_ADMIN_PASSWORD=$(hex)" >>"$local_dir/compose.env"

# shellcheck disable=SC1091
set -a
source "$local_dir/compose.env"
set +a

echo "Building images and starting the control plane"
"${compose[@]}" up -d --build --wait

api="http://127.0.0.1:${API_PORT}"
gateway="https://127.0.0.1:${GATEWAY_PORT}"

echo "Waiting for the gateway CA"
ca_file="$local_dir/ca.crt"
ok=0
for _ in $(seq 1 40); do
	if curl -fsS "$api/v1/ca" -o "$ca_file"; then
		ok=1
		break
	fi
	sleep 1
done
if [[ "$ok" != 1 ]]; then
	echo "gateway CA was not published at $api/v1/ca" >&2
	"${compose[@]}" logs gateway api >&2 || true
	exit 1
fi
chmod 644 "$ca_file"

if [[ ! -f "$local_dir/tenant.id" ]]; then
	# The console bootstrap creates the local tenant before this script
	# mints a token. Fall back to the API when that row is not there yet.
	existing=$("${compose[@]}" exec -T postgres \
		psql -U governance -d governance -tAc \
		"SELECT id::text FROM tenants WHERE name = 'local' ORDER BY created_at LIMIT 1" \
		| tr -d '[:space:]' || true)
	if [[ -n "$existing" ]]; then
		printf '%s\n' "$existing" >"$local_dir/tenant.id"
	else
		tenant_json=$(curl -fsS -X POST "$api/v1/tenants" \
			-H 'Content-Type: application/json' \
			-d '{"name":"local","plan":"oss","retention_days":30}')
		python3 -c 'import json,sys; print(json.loads(sys.argv[1])["id"])' "$tenant_json" >"$local_dir/tenant.id"
	fi
	chmod 600 "$local_dir/tenant.id"
fi
tenant=$(cat "$local_dir/tenant.id")

token_json=$(curl -fsS -X POST "$api/v1/tenants/${tenant}/enrolment-tokens" \
	-H "Content-Type: application/json" \
	-H "X-Tenant-ID: ${tenant}" \
	-H "X-Actor: install" \
	-d '{"ttl_seconds":900}')
python3 - "$token_json" "$local_dir/enrol.env" "$gateway" "$api" "$tenant" "$ca_file" <<'PY'
import json, sys
token = json.loads(sys.argv[1])
path, gateway, api, tenant, ca = sys.argv[2:]
with open(path, "w", encoding="utf-8") as fh:
    fh.write(f"TOKEN={token['token']}\n")
    fh.write(f"EXPIRES_AT={token['expires_at']}\n")
    fh.write(f"GATEWAY_URL={gateway}\n")
    fh.write(f"API_URL={api}\n")
    fh.write(f"TENANT_ID={tenant}\n")
    fh.write(f"CA_FILE={ca}\n")
PY
chmod 600 "$local_dir/enrol.env"

fingerprint=$(python3 - "$ca_file" <<'PY'
import base64, hashlib, re, sys
pem = open(sys.argv[1], "rb").read()
match = re.search(br"-----BEGIN CERTIFICATE-----\s*(.+?)\s*-----END CERTIFICATE-----", pem, re.S)
der = base64.b64decode(re.sub(br"\s+", b"", match.group(1)))
print(hashlib.sha256(der).hexdigest())
PY
)

# shellcheck disable=SC1091
source "$local_dir/enrol.env"

cat <<EOF

Control plane is up.
  Console   http://127.0.0.1:${CONSOLE_PORT}
  Sign in   ${CONSOLE_BOOTSTRAP_EMAIL}
  Password  is CONSOLE_BOOTSTRAP_PASSWORD in ${local_dir}/compose.env
  Grafana   http://127.0.0.1:${GRAFANA_PORT:-3000} (admin, GRAFANA_ADMIN_PASSWORD in the same file)
  API       ${api}
  Gateway   ${gateway}
  Tenant    ${tenant}
  CA file   ${ca_file}
  CA sha256 ${fingerprint}

The enrolment token is single-use and expires at ${EXPIRES_AT}.
Enrol this machine, or copy the CA file to another machine and run:

  $root/deploy/install-endpoint.sh \\
    --url ${gateway} \\
    --token ${TOKEN} \\
    --ca-file ${ca_file}

EOF
