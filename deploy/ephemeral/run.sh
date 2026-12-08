#!/usr/bin/env bash
# Start an isolated control-plane process set, probe it, and tear it down.
# Docker Compose is not used. Passwords are read from PGPASSFILE and from
# services/store/testdb.go. They are not printed and they are not arguments.
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
cd "$root"
export PATH="${HOME}/sdk/go/bin:${PATH}"

pgpass=${PGPASSFILE:-/tmp/governance.pgpass}
if [[ ! -f "$pgpass" ]]; then
	echo "PGPASSFILE is missing; refusing to put a password on the command line" >&2
	exit 1
fi
export PGPASSFILE="$pgpass"

work=$(mktemp -d)
chmod 700 "$work"
pids=()
db=ephemeral_wp6

stop_pids() {
	local pid
	for pid in "${pids[@]+"${pids[@]}"}"; do
		if kill -0 "$pid" 2>/dev/null; then
			kill "$pid" 2>/dev/null || true
		fi
	done
	for pid in "${pids[@]+"${pids[@]}"}"; do
		wait "$pid" 2>/dev/null || true
	done
	pids=()
}

cleanup() {
	stop_pids || true
	psql -h 127.0.0.1 -U governance -d postgres -v ON_ERROR_STOP=1 -c "DROP DATABASE IF EXISTS ${db};" >/dev/null 2>&1 || true
	rm -rf "$work"
}
trap cleanup EXIT

python3 - <<'PY' >"$work/app-password"
import re
text = open("services/store/testdb.go", encoding="utf-8").read()
m = re.search(r"PASSWORD '([^']+)'", text)
if not m:
    raise SystemExit("app password fixture not found")
print(m.group(1), end="")
PY
chmod 600 "$work/app-password"

psql -h 127.0.0.1 -U governance -d postgres -v ON_ERROR_STOP=1 -c "DROP DATABASE IF EXISTS ${db};" >/dev/null
psql -h 127.0.0.1 -U governance -d postgres -v ON_ERROR_STOP=1 -c "CREATE DATABASE ${db};" >/dev/null
psql -h 127.0.0.1 -U governance -d "$db" -v ON_ERROR_STOP=1 <<'SQL' >/dev/null
DO $$
BEGIN
	IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'governance_app') THEN
		CREATE ROLE governance_app LOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE;
	END IF;
END $$;
SQL
# The fixture password is applied on stdin, not as an argument.
psql -h 127.0.0.1 -U governance -d "$db" -v ON_ERROR_STOP=1 >/dev/null <<SQL
ALTER ROLE governance_app WITH LOGIN PASSWORD '$(cat "$work/app-password")' NOSUPERUSER NOBYPASSRLS;
SQL

WORK="$work" python3 - <<PY
import os
pw = ""
for line in open(os.environ["PGPASSFILE"], encoding="utf-8"):
    host, port, _db, user, password = line.rstrip("\n").split(":", 4)
    if host == "127.0.0.1" and port == "5432" and user == "governance":
        pw = password
        break
if not pw:
    raise SystemExit("no pgpass entry for governance")
path = os.environ["WORK"] + "/admin.url"
with open(path, "w", encoding="utf-8") as fh:
    fh.write("postgres://governance:" + pw + "@127.0.0.1:5432/${db}?sslmode=disable")
os.chmod(path, 0o600)
app = open(os.environ["WORK"] + "/app-password", encoding="utf-8").read()
app_path = os.environ["WORK"] + "/app.url"
with open(app_path, "w", encoding="utf-8") as fh:
    fh.write("postgres://governance_app:" + app + "@127.0.0.1:5432/${db}?sslmode=disable")
os.chmod(app_path, 0o600)
PY

build_start=$(date +%s%N)
mkdir -p "$work/bin" "$work/gateway-state"
go build -o "$work/bin/controlplane" ./services/api/cmd/controlplane
go build -o "$work/bin/console" ./console/cmd/console
go build -o "$work/bin/gateway" ./services/gateway/cmd/gateway
build_end=$(date +%s%N)

nats_note="not started"
if curl -fsSL --max-time 60 -o "$work/nats.tgz" \
	https://github.com/nats-io/nats-server/releases/download/v2.12.15/nats-server-v2.12.15-linux-amd64.tar.gz; then
	tar -xzf "$work/nats.tgz" -C "$work"
	nats_bin=$(find "$work" -type f -name nats-server | head -1)
	if [[ -n "$nats_bin" ]]; then
		"$nats_bin" -js -m 18222 -a 127.0.0.1 -p 14222 >"$work/nats.log" 2>&1 &
		pids+=("$!")
		nats_note="started"
	fi
else
	nats_note="download failed"
fi

mkdir -p "$work/redis"
redis-server --port 16379 --bind 127.0.0.1 --protected-mode yes --save "" --appendonly no --dir "$work/redis" --daemonize no >"$work/redis.log" 2>&1 &
pids+=("$!")

admin=$(cat "$work/admin.url")
app=$(cat "$work/app.url")
python3 -c 'import secrets; print(secrets.token_hex(24), end="")' >"$work/bootstrap-password"
chmod 600 "$work/bootstrap-password"

wait_http() {
	local url=$1
	local i
	for i in $(seq 1 60); do
		if curl -fsS --max-time 2 "$url" >/dev/null 2>&1; then
			return 0
		fi
		sleep 0.5
	done
	return 1
}

spin_start=$(date +%s%N)
GOVERNANCE_ADMIN_DATABASE_URL="$admin" \
GOVERNANCE_APP_DATABASE_URL="$app" \
GOVERNANCE_APP_ROLE=governance_app \
GOVERNANCE_HTTP_ADDR=127.0.0.1:18080 \
	"$work/bin/controlplane" >"$work/api.log" 2>&1 &
pids+=("$!")
if ! wait_http http://127.0.0.1:18080/healthz; then
	echo "api did not become healthy" >&2
	cat "$work/api.log" >&2 || true
	exit 1
fi

CONSOLE_BOOTSTRAP_PASSWORD=$(cat "$work/bootstrap-password") \
GOVERNANCE_ADMIN_DATABASE_URL="$admin" \
GOVERNANCE_APP_DATABASE_URL="$app" \
GOVERNANCE_APP_ROLE=governance_app \
CONSOLE_HTTP_ADDR=127.0.0.1:18088 \
CONSOLE_CONTROL_URL=http://127.0.0.1:18080 \
CONSOLE_SPEND_URL=http://127.0.0.1:18080 \
CONSOLE_BOOTSTRAP_EMAIL=admin@ephemeral.localhost \
CONSOLE_BOOTSTRAP_TENANT=ephemeral \
	"$work/bin/console" >"$work/console.log" 2>&1 &
pids+=("$!")
if ! wait_http http://127.0.0.1:18088/login; then
	echo "console did not become healthy" >&2
	cat "$work/console.log" >&2 || true
	exit 1
fi

GOVERNANCE_APP_DATABASE_URL="$app" \
GATEWAY_ADDR=127.0.0.1:18443 \
GATEWAY_STATE_DIR="$work/gateway-state" \
GATEWAY_DNS_NAMES=localhost \
	"$work/bin/gateway" >"$work/gateway.log" 2>&1 &
pids+=("$!")
for i in $(seq 1 60); do
	if GOVERNANCE_APP_DATABASE_URL="$app" GATEWAY_ADDR=127.0.0.1:18443 GATEWAY_STATE_DIR="$work/gateway-state" \
		"$work/bin/gateway" healthcheck >/dev/null 2>&1; then
		break
	fi
	if [[ "$i" == 60 ]]; then
		echo "gateway did not become healthy" >&2
		cat "$work/gateway.log" >&2 || true
		exit 1
	fi
	sleep 0.5
done
spin_end=$(date +%s%N)

api_code=$(curl -s -o "$work/api.body" -w '%{http_code}' --max-time 2 http://127.0.0.1:18080/healthz)
console_code=$(curl -s -o "$work/console.body" -w '%{http_code}' --max-time 2 http://127.0.0.1:18088/login)
redis_pong=$(redis-cli -h 127.0.0.1 -p 16379 ping)
nats_code="not-run"
if [[ "$nats_note" == "started" ]]; then
	nats_code=$(curl -s -o /dev/null -w '%{http_code}' --max-time 2 http://127.0.0.1:18222/healthz || echo fail)
fi
tenant=$(psql -h 127.0.0.1 -U governance -d "$db" -At -c "SELECT count(*) FROM tenants WHERE name = 'ephemeral';")

tear_start=$(date +%s%N)
stop_pids
psql -h 127.0.0.1 -U governance -d postgres -v ON_ERROR_STOP=1 -c "DROP DATABASE IF EXISTS ${db};" >/dev/null
tear_end=$(date +%s%N)
trap - EXIT
rm -rf "$work"

out=deploy/ephemeral/evidence
mkdir -p "$out"
BUILD_START="$build_start" BUILD_END="$build_end" \
SPIN_START="$spin_start" SPIN_END="$spin_end" \
TEAR_START="$tear_start" TEAR_END="$tear_end" \
API_CODE="$api_code" CONSOLE_CODE="$console_code" \
REDIS_PONG="$redis_pong" NATS_NOTE="$nats_note" NATS_CODE="$nats_code" \
TENANT="$tenant" \
python3 - <<'PY'
import json, os
def sec(a, b):
    return (int(b) - int(a)) / 1e9
doc = {
    "database": "ephemeral_wp6",
    "docker_compose": "not run",
    "docker_reason": "docker is not installed on this machine",
    "build_seconds": sec(os.environ["BUILD_START"], os.environ["BUILD_END"]),
    "spin_up_seconds": sec(os.environ["SPIN_START"], os.environ["SPIN_END"]),
    "teardown_seconds": sec(os.environ["TEAR_START"], os.environ["TEAR_END"]),
    "api_health": int(os.environ["API_CODE"]),
    "console_login": int(os.environ["CONSOLE_CODE"]),
    "gateway_health": "ok",
    "redis_ping": os.environ["REDIS_PONG"],
    "redis_port": 16379,
    "nats": os.environ["NATS_NOTE"],
    "nats_health": os.environ["NATS_CODE"],
    "ephemeral_tenant_rows": int(os.environ["TENANT"]),
    "probes_target": "127.0.0.1 ports 18080, 18088, 18443, 16379",
}
with open("deploy/ephemeral/evidence/run.json", "w", encoding="utf-8") as fh:
    json.dump(doc, fh, indent=2)
    fh.write("\n")
print(
    "build_seconds={build_seconds:.6f} spin_up_seconds={spin_up_seconds:.6f} teardown_seconds={teardown_seconds:.6f} api={api_health} console={console_login} tenant_rows={ephemeral_tenant_rows} nats={nats}".format(**doc)
)
PY
