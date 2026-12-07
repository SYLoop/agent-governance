#!/usr/bin/env bash
# Starts Postgres with a password generated in this process, runs the control
# plane, and measures it. Nothing in this file is a credential.
set -euo pipefail

mode=${1:-smoke}
if [[ "$mode" != "smoke" && "$mode" != "full" ]]; then
	echo "usage: run.sh smoke|full" >&2
	exit 2
fi

root=$(cd "$(dirname "$0")/../.." && pwd)
out="$root/acceptance/perf/out"
mkdir -p "$out"
pg_name=${PERF_PG_CONTAINER:-ag-perf-pg}
pg_port=${PERF_PG_PORT:-54329}
api_port=${PERF_API_PORT:-18080}
admin_pw=$(openssl rand -hex 16)
app_pw=$(openssl rand -hex 16)
role=governance_app

cleanup() {
	if [[ -n "${api_pid:-}" ]]; then
		kill "$api_pid" >/dev/null 2>&1 || true
		wait "$api_pid" >/dev/null 2>&1 || true
	fi
	if [[ "${KEEP_PERF_PG:-}" != 1 ]]; then
		docker rm -f "$pg_name" >/dev/null 2>&1 || true
	fi
}
trap cleanup EXIT

docker rm -f "$pg_name" >/dev/null 2>&1 || true
docker run -d --name "$pg_name" \
	-e POSTGRES_USER=governance \
	-e POSTGRES_PASSWORD="$admin_pw" \
	-e POSTGRES_DB=governance \
	-p "127.0.0.1:${pg_port}:5432" \
	postgres:16 >/dev/null

# The Postgres image accepts connections, runs init, shuts down, and starts
# again. pg_isready is true during that first server. Wait for the second
# "ready" line, then retry the role until a query sticks.
ready=0
for _ in $(seq 1 60); do
	n=$(docker logs "$pg_name" 2>&1 | grep -c "database system is ready to accept connections" || true)
	if [[ "$n" -ge 2 ]]; then
		ready=1
		break
	fi
	sleep 1
done
if [[ "$ready" != 1 ]]; then
	echo "postgres did not finish its restart" >&2
	docker logs "$pg_name" >&2 || true
	exit 1
fi

created=0
for _ in $(seq 1 20); do
	if docker exec -i "$pg_name" psql -U governance -d governance -v ON_ERROR_STOP=1 <<SQL
CREATE ROLE ${role} LOGIN PASSWORD '${app_pw}' NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE;
SQL
	then
		created=1
		break
	fi
	sleep 1
done
if [[ "$created" != 1 ]]; then
	echo "postgres did not accept the app role" >&2
	docker logs "$pg_name" >&2 || true
	exit 1
fi

admin_url="postgres://governance:${admin_pw}@127.0.0.1:${pg_port}/governance?sslmode=disable"
app_url="postgres://${role}:${app_pw}@127.0.0.1:${pg_port}/governance?sslmode=disable"

go build -o "$out/controlplane" "$root/services/api/cmd/controlplane"
GOVERNANCE_ADMIN_DATABASE_URL="$admin_url" \
	GOVERNANCE_APP_DATABASE_URL="$app_url" \
	GOVERNANCE_APP_ROLE="$role" \
	GOVERNANCE_HTTP_ADDR="127.0.0.1:${api_port}" \
	"$out/controlplane" >"$out/controlplane.log" 2>&1 &
api_pid=$!

base="http://127.0.0.1:${api_port}"
ok=0
for _ in $(seq 1 40); do
	if curl -fsS "$base/healthz" >/dev/null 2>&1; then
		ok=1
		break
	fi
	if ! kill -0 "$api_pid" 2>/dev/null; then
		echo "control plane exited" >&2
		cat "$out/controlplane.log" >&2 || true
		exit 1
	fi
	sleep 0.5
done
if [[ "$ok" != 1 ]]; then
	echo "control plane did not become healthy" >&2
	cat "$out/controlplane.log" >&2 || true
	exit 1
fi

PERF_PG_CONTAINER="$pg_name" python3 - "$out/env.json" <<'PY'
import json, os, platform, subprocess, sys
out = sys.argv[1]
cpu = ""
mem = ""
try:
    for line in open("/proc/cpuinfo", encoding="utf-8", errors="replace"):
        if line.startswith("model name"):
            cpu = line.split(":", 1)[1].strip()
            break
except OSError:
    pass
try:
    for line in open("/proc/meminfo", encoding="utf-8", errors="replace"):
        if line.startswith("MemTotal:"):
            mem = line.split(":", 1)[1].strip()
            break
except OSError:
    pass
pg = subprocess.check_output(
    ["docker", "exec", os.environ.get("PERF_PG_CONTAINER", "ag-perf-pg"), "postgres", "--version"],
    text=True,
).strip()
go = subprocess.check_output(["go", "version"], text=True).strip()
doc = {
    "go": go,
    "python": platform.python_version(),
    "uname": platform.platform(),
    "machine": platform.machine(),
    "cpu_model": cpu,
    "mem_total": mem,
    "postgres": pg,
}
with open(out, "w", encoding="utf-8") as fh:
    json.dump(doc, fh, indent=2)
    fh.write("\n")
print(json.dumps(doc, indent=2))
PY

cd "$root/acceptance/perf"
go run . -base "$base" -mode "$mode" -out "$out/results.json"
echo "perf results: $out/results.json"
echo "environment: $out/env.json"
