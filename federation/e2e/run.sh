#!/usr/bin/env bash
# End-to-end run of the federation gateway against the real control plane
# (Postgres) and the real spend service. Captures every acceptance scenario as
# JSON under $EVIDENCE (default federation/evidence) and fails on any mismatch.
#
# Needs GOVERNANCE_TEST_DATABASE_URL (an admin DSN), Go, python3, curl, psql.
# Tokens come from devtoken, a local stand-in issuer until the Auth0 tenant
# exists; no token is ever written to the evidence.
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
fed=$root/federation
: "${GOVERNANCE_TEST_DATABASE_URL:?GOVERNANCE_TEST_DATABASE_URL is required}"
evidence=${EVIDENCE:-$fed/evidence}
work=$(mktemp -d)
mkdir -p "$evidence" "$work/bin"
pids=()
cleanup() {
	for p in "${pids[@]}"; do kill "$p" 2>/dev/null || true; done
	wait 2>/dev/null || true
	rm -rf "$work"
}
trap cleanup EXIT

bash "$fed/scripts/install-tools.sh" >/dev/null
fedbin=${FED_BIN:-$fed/.bin}

echo "== build"
(cd "$root" && go build -o "$work/bin/controlplane" ./services/api/cmd/controlplane \
	&& go build -o "$work/bin/spend" ./services/spend/cmd/spend \
	&& go build -o "$work/bin/federation" ./federation/cmd/federation \
	&& go build -o "$work/bin/latency" ./federation/cmd/latency \
	&& go build -o "$work/bin/devtoken" ./auth/cmd/devtoken)

echo "== database"
admin=$GOVERNANCE_TEST_DATABASE_URL
psql "$admin" -v ON_ERROR_STOP=1 -q <<'SQL'
DO $$ BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'governance_app') THEN
    CREATE ROLE governance_app LOGIN PASSWORD 'governance_app';
  END IF;
END $$;
SQL
app=$(python3 -c 'import sys,urllib.parse as u; p=u.urlsplit(sys.argv[1]); print(p._replace(netloc="governance_app:governance_app@"+p.hostname+(":"+str(p.port) if p.port else "")).geturl())' "$admin")

CP=127.0.0.1:19180 SP=127.0.0.1:19181 GOV=127.0.0.1:4001 SPG=127.0.0.1:4002 EDGE=127.0.0.1:4080
start() { # name cmd...
	local name=$1
	shift
	"$@" >"$work/$name.log" 2>&1 &
	pids+=($!)
	eval "pid_$name=$!"
}
wait_http() { # url
	for _ in $(seq 1 100); do
		curl -sf -o /dev/null "$1" && return 0
		sleep 0.2
	done
	echo "not ready: $1" >&2
	tail -20 "$work"/*.log >&2
	exit 1
}

echo "== start control plane and spend service"
GOVERNANCE_ADMIN_DATABASE_URL=$admin GOVERNANCE_APP_DATABASE_URL=$app GOVERNANCE_APP_ROLE=governance_app \
	GOVERNANCE_HTTP_ADDR=$CP OTEL_SDK_DISABLED=true start controlplane "$work/bin/controlplane"
SPEND_HTTP_ADDR=$SP OTEL_SDK_DISABLED=true start spend "$work/bin/spend"
wait_http "http://$CP/healthz"
wait_http "http://$SP/healthz"

echo "== issuer"
"$work/bin/devtoken" keygen -dir "$work"
export AUTH_ISSUER=https://issuer.e2e.invalid/ AUTH_AUDIENCE=https://api.agent-governance.local AUTH_JWKS_URL=file://$work/jwks.json
mint() { "$work/bin/devtoken" mint -key "$work/key.pem" -iss "$AUTH_ISSUER" -aud "$AUTH_AUDIENCE" "$@"; }

echo "== seed through the real APIs"
json() { python3 -c "import json,sys; print(json.load(sys.stdin)$1)"; }
tenant=$(curl -sf -X POST "http://$CP/v1/tenants" -H 'X-Actor: e2e' -d '{"name":"federation-e2e"}' | json '["id"]')
other=$(curl -sf -X POST "http://$CP/v1/tenants" -H 'X-Actor: e2e' -d '{"name":"federation-e2e-other"}' | json '["id"]')
cph=(-H "X-Tenant-ID: $tenant" -H 'X-Actor: e2e')
ep=$(curl -sf -X POST "http://$CP/v1/tenants/$tenant/endpoints" "${cph[@]}" \
	-d '{"hostname":"build-01","os":"linux","endpoint_version":"1.4.2"}' | json '["id"]')
curl -sf -X POST "http://$CP/v1/tenants/$tenant/endpoints/$ep/harnesses" "${cph[@]}" \
	-d '{"instances":[{"family":"claude-code","version":"2.1.0","config_hash":"sha256:e2e"}]}' >/dev/null
curl -sf -X POST "http://$CP/v1/tenants/$tenant/endpoints/$ep/touch" "${cph[@]}" >/dev/null
now=$(date -u +%Y-%m-%dT%H:%M:%SZ)
curl -sf -X POST "http://$SP/v1/usage" -d "{\"event_id\":\"e2e-1\",\"tenant_id\":\"$tenant\",\"user_id\":\"u1\",\"endpoint_id\":\"$ep\",\"harness_id\":\"claude-code\",\"model\":\"example-large\",\"session_id\":\"s1\",\"input_tokens\":120000,\"output_tokens\":8000,\"cache_tokens\":0,\"occurred_at\":\"$now\",\"metering\":\"api_key\"}" >/dev/null

echo "== start subgraphs, router, edge"
CONTROL_PLANE_URL=http://$CP LISTEN_ADDR=$GOV start governance "$work/bin/federation" governance
SPEND_URL=http://$SP LISTEN_ADDR=$SPG start spendsg "$work/bin/federation" spend
APOLLO_ELV2_LICENSE=accept APOLLO_TELEMETRY_DISABLED=1 \
	start router "$fedbin/router" --supergraph "$fed/supergraph.graphql" --config "$fed/router.yaml"
ROUTER_URL=http://127.0.0.1:4000 LISTEN_ADDR=$EDGE start edge "$work/bin/federation" edge
wait_http "http://$GOV/healthz"
wait_http "http://$SPG/healthz"
wait_http "http://127.0.0.1:8088/health"
wait_http "http://$EDGE/healthz"

admin_tok=$(mint -sub e2e-admin -tenant "$tenant" -roles admin)
viewer_tok=$(mint -sub e2e-viewer -tenant "$tenant" -roles viewer)
other_tok=$(mint -sub e2e-other -tenant "$other" -roles admin)
expired_tok=$(mint -sub e2e-admin -tenant "$tenant" -roles admin -ttl -1h)

Q='{"query":"{ endpoints { id hostname version harnesses { family version } auditEvents(limit: 5) { action actor } spend(days: 30) { costUSD inputTokens outputTokens apiKeyEvents } } }"}'
gql() { # name url [token] -> writes $evidence/name.json with status
	local name=$1 url=$2 tok=${3:-}
	local args=(-s -o "$work/body" -w '%{http_code}' -H 'Content-Type: application/json' -d "$Q")
	[[ -n "$tok" ]] && args+=(-H "Authorization: Bearer $tok")
	local code
	code=$(curl "${args[@]}" "$url")
	python3 - "$code" "$work/body" "$evidence/$name.json" "$tenant" "$ep" "$other" <<'PY'
import json, sys
code, body, out, tenant, ep, other = sys.argv[1:]
raw = open(body).read()
try:
    b = json.loads(raw)
except ValueError:
    b = raw
# Tenant and endpoint ids are random per run; keep them but label them.
json.dump({"http_status": int(code), "ids": {"tenant": tenant, "endpoint": ep, "other_tenant": other}, "response": b},
          open(out, "w"), indent=2, sort_keys=True)
PY
	echo "$name: HTTP $code"
}
check() { # name python-expression over r (the response) and s (status)
	python3 - "$evidence/$1.json" "$2" <<'PY' || { echo "FAIL $1: $2" >&2; cat "$evidence/$1.json" >&2; exit 1; }
import json, sys
d = json.load(open(sys.argv[1])); r = d["response"]; s = d["http_status"]; ids = d["ids"]
def errs(code=None, service=None):
    out = []
    for e in (r.get("errors") or []):
        x = e.get("extensions") or {}
        if (code is None or x.get("code") == code) and (service is None or x.get("service") == service):
            out.append(e)
    return out
assert eval(sys.argv[2]), sys.argv[2]
PY
	echo "PASS $1"
}

echo "== scenarios"
gql federated-admin "http://$EDGE/" "$admin_tok"
check federated-admin 's == 200 and not r.get("errors") and r["data"]["endpoints"][0]["id"] == ids["endpoint"] and r["data"]["endpoints"][0]["hostname"] == "build-01" and r["data"]["endpoints"][0]["harnesses"][0]["family"] == "claude-code" and len(r["data"]["endpoints"][0]["auditEvents"]) >= 1 and r["data"]["endpoints"][0]["spend"]["inputTokens"] == 120000 and r["data"]["endpoints"][0]["spend"]["costUSD"] not in ("0", "")'

gql no-token "http://$EDGE/"
check no-token 's == 401 and errs("UNAUTHENTICATED")'

gql expired-token "http://$EDGE/" "$expired_tok"
check expired-token 's == 401'

gql viewer-audit-forbidden "http://$EDGE/" "$viewer_tok"
check viewer-audit-forbidden 's == 200 and r["data"]["endpoints"][0]["auditEvents"] is None and r["data"]["endpoints"][0]["spend"]["inputTokens"] == 120000 and r["data"]["endpoints"][0]["hostname"] == "build-01" and errs("FORBIDDEN", "governance") and all(e["path"][-1] == "auditEvents" for e in r["errors"])'

gql other-tenant "http://$EDGE/" "$other_tok"
check other-tenant 's == 200 and r["data"]["endpoints"] == []'

gql subgraph-bypass-no-token "http://$GOV/query"
check subgraph-bypass-no-token 's == 401'

echo "== spend subgraph outage"
kill "$pid_spendsg"
wait "$pid_spendsg" 2>/dev/null || true
gql spend-outage "http://$EDGE/" "$admin_tok"
check spend-outage 's == 200 and r["data"]["endpoints"][0]["hostname"] == "build-01" and r["data"]["endpoints"][0]["harnesses"] and r["data"]["endpoints"][0]["spend"] is None and r.get("errors") and len(errs("SUBREQUEST_HTTP_ERROR", "spend")) == len(r["errors"])'
SPEND_URL=http://$SP LISTEN_ADDR=$SPG start spendsg "$work/bin/federation" spend
wait_http "http://$SPG/healthz"
gql spend-recovered "http://$EDGE/" "$admin_tok"
check spend-recovered 's == 200 and not r.get("errors") and r["data"]["endpoints"][0]["spend"]["inputTokens"] == 120000'

# Cross-system scenarios need the two upstreams outside this repo (Agentic
# Retrieval Platform POST /query, Real-Time Data Platform read API). CI has no
# access to them, so this part runs only when their URLs are given.
if [[ -n "${RETRIEVAL_URL:-}" && -n "${DATA_PLATFORM_URL:-}" ]]; then
	echo "== cross-system: retrieval and data-platform subgraphs"
	: "${DATA_PLATFORM_API_KEY:?DATA_PLATFORM_API_KEY is required with DATA_PLATFORM_URL}"
	RAGSG=127.0.0.1:4003 DPSG=127.0.0.1:4004
	start_rag() { RETRIEVAL_URL=$RETRIEVAL_URL LISTEN_ADDR=$RAGSG start ragsg "$work/bin/federation" retrieval; }
	start_rag
	DATA_PLATFORM_TENANT_ID=$tenant LISTEN_ADDR=$DPSG start dpsg "$work/bin/federation" dataplatform
	wait_http "http://$RAGSG/healthz"
	wait_http "http://$DPSG/healthz"
	Q='{"query":"{ endpoints { id hostname harnesses { family } documents(limit: 2) { id title score } } search(question: \"How do I roll back a deployment?\", limit: 2) { backend documents { id title score } } dailyRevenue(days: 3650) { date currency orders capturedRevenue highRiskPayments } }"}'
	gql cross-system-admin "http://$EDGE/" "$admin_tok"
	check cross-system-admin 's == 200 and not r.get("errors") and r["data"]["endpoints"][0]["hostname"] == "build-01" and r["data"]["endpoints"][0]["harnesses"][0]["family"] == "claude-code" and len(r["data"]["endpoints"][0]["documents"]) == 2 and len(r["data"]["search"]["documents"]) == 2 and len(r["data"]["dailyRevenue"]) >= 1'
	gql cross-system-viewer "http://$EDGE/" "$viewer_tok"
	check cross-system-viewer 's == 200 and r["data"]["dailyRevenue"] is None and r["data"]["search"]["documents"] and r["data"]["endpoints"][0]["documents"] and len(errs("FORBIDDEN", "dataplatform")) == len(r["errors"]) == 1'
	gql cross-system-other-tenant "http://$EDGE/" "$other_tok"
	check cross-system-other-tenant 's == 200 and r["data"]["dailyRevenue"] is None and r["data"]["endpoints"] == [] and len(errs("FORBIDDEN", "dataplatform")) == len(r["errors"]) == 1'
	kill "$pid_ragsg"
	wait "$pid_ragsg" 2>/dev/null || true
	gql retrieval-outage "http://$EDGE/" "$admin_tok"
	check retrieval-outage 's == 200 and r["data"]["endpoints"][0]["hostname"] == "build-01" and r["data"]["endpoints"][0]["documents"] is None and r["data"]["search"] is None and len(r["data"]["dailyRevenue"]) >= 1 and r.get("errors") and len(errs("SUBREQUEST_HTTP_ERROR", "retrieval")) == len(r["errors"])'
	start_rag
	wait_http "http://$RAGSG/healthz"
	gql retrieval-recovered "http://$EDGE/" "$admin_tok"
	check retrieval-recovered 's == 200 and not r.get("errors") and r["data"]["endpoints"][0]["documents"]'
else
	echo "== cross-system: skipped (set RETRIEVAL_URL, DATA_PLATFORM_URL and DATA_PLATFORM_API_KEY to run it)"
fi

echo "== latency"
TOKEN=$admin_tok "$work/bin/latency" -graphql "http://$EDGE/" -control-plane "http://$CP" -spend "http://$SP" -tenant "$tenant" -n "${LATENCY_N:-200}" \
	| python3 -c 'import json,sys; d=json.load(sys.stdin); json.dump(d, open(sys.argv[1],"w"), indent=2, sort_keys=True); print(json.dumps(d))' "$evidence/latency.json"

echo "federation e2e: all scenarios passed"
