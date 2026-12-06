# TEST-REPORT

Package: services/policy, with store and API coverage for the decision path
Component: WP0.5 component 7 — MCP allowlist and light model policy
Date: 2026-12-06
Commit: implementation `704d70d3e2e14e955532d569b7660dec387c5530` on `wp05-mcp-allowlist`

## Scope

Unit tests of MCP and model evaluation, plus Postgres tests that a stored policy version decides, audits, and stays inside the tenant. Not covered: a live endpoint agent, a browser, or a harness actually launching a server.

## Commands

Working directory: repository root. Toolchain: `go1.27.4 linux/amd64`, golangci-lint `v2.15.0`, PostgreSQL 16.15.

```sh
make fmt-check
make lint
make test
GOVERNANCE_TEST_DATABASE_URL=postgres://governance:governance@127.0.0.1:5432/governance?sslmode=disable make integration
```

Counts below are from `go test -json -count=1 ./...` in each `go.work` module, repeated with `-tags integration` and the same database URL. Both commands exited 0. The database password is the CI throwaway (`governance` / `governance` for the admin URL, and the test creates `governance_app` / `governance_app`). It is not a production secret.

## Unit tests

Workspace: 132 passed, 0 failed.

`services/policy` (including `metrics`): 41 passed, 0 failed. Of those, 30 are new. They assert:

- Pinned command allowed, including uppercase hash folded to lowercase
- Unknown server blocked when mode is deny or empty, flagged when mode is flagged
- Empty allowlist blocks every server
- Missing `mcp` or `models` section is `unset`, not allow
- Hash drift blocked; `toolset_change` whose current hash is not the pin flagged when rug-pull mode is flag; re-pin to the current hash allowed and the finding kind kept
- Unpinned allowlisted server with a `toolset_change` finding blocked (`block` mode)
- Pin with no hash yet flagged `hash_unobserved`, not blocked
- A finding for a different server does not drift this one
- An unknown server stays unknown even when it has a `toolset_change` finding; the finding kind is still reported
- `*` does not match a command that contains `/`; `**` does; a more specific pinned entry beats `**`
- `https://host/*` matches one path segment and not two; `https://*.example.com/**` matches a subdomain and not `evil.com`
- `https://user:token@host/path?key=secret#frag` is decided and returned as `https://host/path`
- Package token: `npx -y @scope/pkg`, quoted args, `npm exec`, `docker run`, `python -m`, `uv x`, executable base name
- A package rule does not match an http URL
- Empty command does not match `**`
- Two equal commands: the entry whose pin equals the observed hash wins
- A disabled server is still decided and `disabled` is true
- Name glob and transport must both match
- Invalid mode, missing identity, command plus URL, bad glob, URL userinfo, URL query, short hash, bad transport
- Tool-call deny is unchanged when `mcp` is set
- JSON round trip keeps `mcp`, `models`, and `budget_rules`
- Model allow for `claude-*` on `claude-code`; other model hits the default deny
- `cursor` matches a `grok` provider rule; `grok-4` derives provider `xai` and does not match an openai deny
- `anthropic/claude-sonnet` derives `anthropic`; `local-llama` has an empty provider; explicit provider wins over the prefix
- First matching model rule wins
- Model `*` does not match `openai/gpt-5`; `**` does; empty model id does not match `**`
- Model default allow; invalid hold, harness glob, model glob, and provider whitespace rejected
- Harness `*` matches every harness

## Integration tests

Workspace with `-tags integration`: 140 passed, 0 failed. That includes the 132 unit tests. The Postgres tests that this component added both passed:

- `services/store` `TestDecisionsAreVersionedAuditedAndIsolated`: version 1 flags an unknown server, version 2 blocks it, hash drift is a rug pull, model allow and deny follow the stored document, a team assignment beats a tenant assignment of a newer version, the other tenant gets not-found and an empty audit list, the chain verifies, and a URL with userinfo is stored without that userinfo.
- `services/api` `TestHTTPDecisionsAllowDenyDriftAndIsolation`: the four HTTP routes allow, block unknown, flag hash drift, deny a model that is not on the harness list, allow `cursor` + `grok-*`, use the team assignment, return 404 across tenants, return 403 when `X-Tenant-ID` does not match the path, and the audit payload does not contain the test URL's userinfo or query.

`make integration` printed `ok` for `services/store` (0.116s) and `services/api` (0.243s).

## End-to-end tests

No end-to-end run. Nothing here starts the control-plane binary, enrols a machine, and receives a real inventory report from `endpoint/agent`. The HTTP tests use `httptest` and the inventory JSON shapes.

## Live tests

None. No cloud account, no hosted API, no device. PostgreSQL was local 16.15, the same major version as the CI service image `postgres:16`.

## User-perspective tests

A caller with `X-Tenant-ID` and `X-Actor` can create a policy that contains `mcp` and `models`, then POST a server list and a usage list and read `allowed`, `flagged`, `blocked`, `allow`, `deny`, or `unset`. An endpoint id resolves the assigned version, including a team policy over a tenant policy. A second tenant cannot read or decide the first tenant's policy. That path was exercised in `TestHTTPDecisionsAllowDenyDriftAndIsolation`. No browser session was used.

## Performance

No performance claim. The new tests were not timed as a benchmark. The store integration test for this component finished inside the 0.116s package run. Propagation numbers from component 2 are unchanged and were not re-measured.

## Failures and negatives

No failed test in the commands above. Coverage that is still missing:

- The endpoint agent never calls the decision API, so a rug pull is not shown blocking a process.
- Per-tool allow and deny inside one server is not tested because it is not implemented.
- Model decisions are not tested against a stored session row, because there is no session table.
- Provider ids outside the prefix list and the `provider/model` form are only covered by `local-llama` (empty provider, default deny).
- Concurrent reassignment during an endpoint decision is not tested.
- Race detector was not run. CI does not run it either.
- `go test ./...` at the repository root still fails because of `go.work`. Use `make test`.

## Evidence

Local `go test -json -count=1` totals: unit 132 passed / 0 failed; `-tags integration` 140 passed / 0 failed. `make fmt-check` and `make lint` exited 0, lint reporting `0 issues` per module.

GitHub Actions run `47619442875` on pull request #5, head `9c89aca032fec3c62cac6fec2d1b7cf40fab8bc1`, conclusion `success`: https://github.com/yansigit/agent-governance/actions/runs/47619442875

- `format` success, https://github.com/yansigit/agent-governance/actions/runs/47619442875/job/145986965373
- `lint` success, https://github.com/yansigit/agent-governance/actions/runs/47619442875/job/145986965316
- `unit-tests` success, https://github.com/yansigit/agent-governance/actions/runs/47619442875/job/145986965061
- `integration-tests` success, https://github.com/yansigit/agent-governance/actions/runs/47619442875/job/145986965279
- `ci-gate` success, https://github.com/yansigit/agent-governance/actions/runs/47619442875/job/145987388595

GitGuardian on that commit reported no secrets: https://github.com/yansigit/agent-governance/runs/145986961634. The docs commit that records these URLs does not re-run the tests by itself; CI on that commit is a separate run.
