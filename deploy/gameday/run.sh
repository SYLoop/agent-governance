#!/usr/bin/env bash
# Game-day: kill the control plane, restart it with the incident runbook,
# and restore a dump of the database. Passwords stay in files.
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
cd "$root"
export PATH="${HOME}/sdk/go/bin:${PATH}"

pgpass=${PGPASSFILE:-/tmp/governance.pgpass}
if [[ ! -f "$pgpass" ]]; then
	echo "PGPASSFILE is missing" >&2
	exit 1
fi
export PGPASSFILE="$pgpass"

state=$(mktemp -d)
chmod 700 "$state"
db=ephemeral_gameday

drop_db() {
	psql -h 127.0.0.1 -U governance -d postgres -v ON_ERROR_STOP=1 >/dev/null <<SQL
SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = '${db}' AND pid <> pg_backend_pid();
DROP DATABASE IF EXISTS ${db};
SQL
}

cleanup() {
	if [[ -f "$state/api.pid" ]]; then
		kill "$(cat "$state/api.pid")" 2>/dev/null || true
	fi
	drop_db || true
	rm -rf "$state"
}
trap cleanup EXIT

python3 - <<'PY' >"$state/app-password"
import re
text = open("services/store/testdb.go", encoding="utf-8").read()
m = re.search(r"PASSWORD '([^']+)'", text)
if not m:
    raise SystemExit("app password fixture not found")
print(m.group(1), end="")
PY
chmod 600 "$state/app-password"

drop_db
psql -h 127.0.0.1 -U governance -d postgres -v ON_ERROR_STOP=1 -c "CREATE DATABASE ${db};" >/dev/null
psql -h 127.0.0.1 -U governance -d "$db" -v ON_ERROR_STOP=1 >/dev/null <<'SQL'
DO $$
BEGIN
	IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'governance_app') THEN
		CREATE ROLE governance_app LOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE;
	END IF;
END $$;
SQL
psql -h 127.0.0.1 -U governance -d "$db" -v ON_ERROR_STOP=1 >/dev/null <<SQL
ALTER ROLE governance_app WITH LOGIN PASSWORD '$(cat "$state/app-password")' NOSUPERUSER NOBYPASSRLS;
SQL

WORK="$state" python3 - <<PY
import os
pw = ""
for line in open(os.environ["PGPASSFILE"], encoding="utf-8"):
    host, port, _db, user, password = line.rstrip("\n").split(":", 4)
    if host == "127.0.0.1" and port == "5432" and user == "governance":
        pw = password
        break
if not pw:
    raise SystemExit("no pgpass entry for governance")
app = open(os.environ["WORK"] + "/app-password", encoding="utf-8").read()
path = os.environ["WORK"] + "/api.env"
with open(path, "w", encoding="utf-8") as fh:
    fh.write("GOVERNANCE_ADMIN_DATABASE_URL=postgres://governance:" + pw + "@127.0.0.1:5432/${db}?sslmode=disable\n")
    fh.write("GOVERNANCE_APP_DATABASE_URL=postgres://governance_app:" + app + "@127.0.0.1:5432/${db}?sslmode=disable\n")
    fh.write("GOVERNANCE_APP_ROLE=governance_app\n")
    fh.write("GOVERNANCE_HTTP_ADDR=127.0.0.1:19080\n")
os.chmod(path, 0o600)
PY

mkdir -p "$state/bin"
go build -o "$state/bin/controlplane" ./services/api/cmd/controlplane
cp "$state/bin/controlplane" "$state/bin/controlplane.prev"
chmod 755 "$state/bin/controlplane.prev"

iso() { date -u +%Y-%m-%dT%H:%M:%S.%NZ; }
ns() { date +%s%N; }

started=$(iso)
bash docs/runbooks/restart-api.sh "$state"
for i in $(seq 1 60); do
	if curl -fsS --max-time 2 http://127.0.0.1:19080/healthz >/dev/null 2>&1; then
		break
	fi
	if [[ "$i" == 60 ]]; then
		echo "api did not start" >&2
		cat "$state/api.log" >&2 || true
		exit 1
	fi
	sleep 0.2
done
healthy=$(iso)

psql -h 127.0.0.1 -U governance -d "$db" -v ON_ERROR_STOP=1 >/dev/null <<'SQL'
INSERT INTO tenants (id, tenant_id, name, plan, retention_days, created_at)
VALUES ('11111111-1111-4111-8111-111111111111', '11111111-1111-4111-8111-111111111111', 'gameday', 'oss', 30, now());
SQL

dump_start=$(ns)
pg_dump -h 127.0.0.1 -U governance -d "$db" -Fc -f "$state/backup.dump"
dump_end=$(ns)

kill "$(cat "$state/api.pid")"
wait "$(cat "$state/api.pid")" 2>/dev/null || true
killed=$(iso)

probes=0
failures=0
probe_start=$(ns)
while [[ $(( $(ns) - probe_start )) -lt 1000000000 ]]; do
	probes=$((probes + 1))
	if ! curl -fsS --max-time 1 http://127.0.0.1:19080/healthz >/dev/null 2>&1; then
		failures=$((failures + 1))
	fi
done
if [[ "$failures" -lt 1 ]]; then
	echo "kill did not produce a failed probe" >&2
	exit 1
fi

bash docs/runbooks/restart-api.sh "$state"
for i in $(seq 1 60); do
	if curl -fsS --max-time 2 http://127.0.0.1:19080/healthz >/dev/null 2>&1; then
		break
	fi
	if [[ "$i" == 60 ]]; then
		echo "api did not recover" >&2
		cat "$state/api.log" >&2 || true
		exit 1
	fi
	sleep 0.2
done
recovered=$(iso)

rollback_started=$(iso)
rollback_start=$(ns)
rm -f "$state/bin/controlplane"
cp "$state/bin/controlplane.prev" "$state/bin/controlplane"
chmod 755 "$state/bin/controlplane"
bash docs/runbooks/restart-api.sh "$state"
for i in $(seq 1 60); do
	if curl -fsS --max-time 2 http://127.0.0.1:19080/healthz >/dev/null 2>&1; then
		break
	fi
	if [[ "$i" == 60 ]]; then
		echo "rollback did not become healthy" >&2
		cat "$state/api.log" >&2 || true
		exit 1
	fi
	sleep 0.2
done
rollback_healthy=$(iso)
rollback_end=$(ns)
rollback_healthz=$(curl -sS -o /dev/null -w '%{http_code}' --max-time 2 http://127.0.0.1:19080/healthz)
prev_sha=$(sha256sum "$state/bin/controlplane.prev" | awk 'NR==1 {print $1}')
run_sha=$(sha256sum "$state/bin/controlplane" | awk 'NR==1 {print $1}')
if [[ "$rollback_healthz" != "200" || "$prev_sha" != "$run_sha" || -z "$prev_sha" ]]; then
	echo "rollback healthz=${rollback_healthz} prev=${prev_sha} running=${run_sha}" >&2
	exit 1
fi

kill "$(cat "$state/api.pid")"
wait "$(cat "$state/api.pid")" 2>/dev/null || true

restore_start=$(ns)
drop_db
psql -h 127.0.0.1 -U governance -d postgres -v ON_ERROR_STOP=1 -c "CREATE DATABASE ${db};" >/dev/null
pg_restore -h 127.0.0.1 -U governance -d "$db" --no-owner --exit-on-error "$state/backup.dump"
restore_end=$(ns)
rows=$(psql -h 127.0.0.1 -U governance -d "$db" -At -c "SELECT count(*) FROM tenants WHERE name = 'gameday';")

mkdir -p deploy/gameday/evidence
STARTED="$started" HEALTHY="$healthy" KILLED="$killed" RECOVERED="$recovered" \
DUMP_START="$dump_start" DUMP_END="$dump_end" \
RESTORE_START="$restore_start" RESTORE_END="$restore_end" \
PROBES="$probes" FAILURES="$failures" ROWS="$rows" \
ROLLBACK_STARTED="$rollback_started" ROLLBACK_HEALTHY="$rollback_healthy" \
ROLLBACK_START="$rollback_start" ROLLBACK_END="$rollback_end" \
ROLLBACK_HEALTHZ="$rollback_healthz" PREV_SHA="$prev_sha" RUN_SHA="$run_sha" \
python3 - <<'PY'
import json, os
def sec(a, b):
    return (int(b) - int(a)) / 1e9
doc = {
    "started_at": os.environ["STARTED"],
    "healthy_at": os.environ["HEALTHY"],
    "killed_at": os.environ["KILLED"],
    "recovered_at": os.environ["RECOVERED"],
    "restart_command": "bash docs/runbooks/restart-api.sh \"$STATE_DIR\"",
    "probes_while_down": int(os.environ["PROBES"]),
    "failed_probes": int(os.environ["FAILURES"]),
    "dump_seconds": sec(os.environ["DUMP_START"], os.environ["DUMP_END"]),
    "restore_seconds": sec(os.environ["RESTORE_START"], os.environ["RESTORE_END"]),
    "tenant_rows_after_restore": int(os.environ["ROWS"]),
    "rollback": "ran",
    "rollback_started_at": os.environ["ROLLBACK_STARTED"],
    "rollback_healthy_at": os.environ["ROLLBACK_HEALTHY"],
    "rollback_seconds": sec(os.environ["ROLLBACK_START"], os.environ["ROLLBACK_END"]),
    "rollback_healthz": int(os.environ["ROLLBACK_HEALTHZ"]),
    "previous_binary_sha256": os.environ["PREV_SHA"],
    "running_binary_sha256": os.environ["RUN_SHA"],
    "previous_binary": "copy of this run's build, saved before the process started",
    "docker_compose": "not run",
    "second_site": "not run",
}
with open("deploy/gameday/evidence/timeline.json", "w", encoding="utf-8") as fh:
    json.dump(doc, fh, indent=2)
    fh.write("\n")
print(
    "failed_probes={failed_probes} probes={probes_while_down} dump_seconds={dump_seconds:.6f} restore_seconds={restore_seconds:.6f} tenant_rows={tenant_rows_after_restore} rollback_seconds={rollback_seconds:.6f} rollback_healthz={rollback_healthz}".format(**doc)
)
PY

trap - EXIT
cleanup
