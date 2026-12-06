# BUILD-REPORT

Package: services/policy (evaluation), services/store (versioned persistence and audit), services/api (decision HTTP)
Component: WP0.5 component 7 — MCP allowlist and light model policy
Date: 2026-12-06
Commit: implementation `704d70d3e2e14e955532d569b7660dec387c5530` on `wp05-mcp-allowlist`. The CI links below were added in a later docs commit.

## What was built

MCP allowlist and light model policy on the existing versioned policy document. No new contract module and no schema change. `mcp` and `models` are optional JSON on the document `services/policy` already stores as an immutable `policy_versions` row.

`EvaluateMCP` decides each inventory server:

- Identity is a stdio command, an http URL, or a package token parsed from a stdio command (`npx`, `uvx`, `docker`, `python -m`, and a direct executable's base name). Name and transport are optional extra constraints.
- A matching entry may pin the tool-list hash. Comparison is case-insensitive hex.
- Unknown servers follow `unknown_mode`: `flag` / `flagged` → `flagged`, `deny` / `block` / `blocked` / empty → `blocked`.
- A pinned hash that differs from the observed hash, or a `toolset_change` finding on an allowlisted server whose current hash is not the pin, is a rug pull and follows `rug_pull_mode`.
- A pin with no observed hash yet is `flagged` / `hash_unobserved`, so a later observation can still be compared. It is not blocked.
- Globs match path rules already in the engine: `*` does not cross `/`, `**` does. The most specific match wins. Equal specificity prefers a pin that equals the observed hash, then the earlier entry.
- URL userinfo, query, and fragment are stripped before the decision is returned. A policy URL that contains them is rejected.
- A missing `mcp` section returns `configured: false` and effect `unset`. That is not an allow. Tool-call `Evaluate` ignores the section.

`EvaluateModels` decides caller-supplied usage (harness, model id, optional provider). Rules are first-match allow or deny. Empty default denies. `cursor` and `grok` are one harness family. Provider is the explicit value, else the segment before `/`, else a prefix heuristic. A missing `models` section is `unset`, not allow.

HTTP for enforcement:

- `POST /v1/tenants/{tenantID}/policies/{policyID}/decisions/mcp`
- `POST /v1/tenants/{tenantID}/policies/{policyID}/decisions/models` (`version` 0 is latest)
- `POST /v1/tenants/{tenantID}/endpoints/{endpointID}/decisions/mcp`
- `POST /v1/tenants/{tenantID}/endpoints/{endpointID}/decisions/models`

Endpoint routes use the assigned version. Precedence is unchanged: endpoint, user, team, tenant. A newer version that is not assigned is not used. Each call appends `policy.decide.mcp` or `policy.decide.model` to that tenant's hash chain. Another tenant gets not-found and does not see the audit rows.

## Commands

Working directory: repository root. Toolchain: `go1.27.4 linux/amd64`, golangci-lint `v2.15.0`, PostgreSQL 16.15 for integration. `PATH` included that Go toolchain because `/usr/bin/go` is 1.22 and cannot download 1.27 in this environment.

```sh
make fmt-check
make lint
make test
GOVERNANCE_TEST_DATABASE_URL=postgres://governance:governance@127.0.0.1:5432/governance?sslmode=disable make integration
```

Pass/fail counts came from `go test -json -count=1 ./...` per module in `go.work`, and the same command with `-tags integration`. The database user and password are the throwaway already in `.github/workflows/ci.yml` and the repository README. They are not a production secret.

## Test results

`make fmt-check` printed nothing and exited 0. `make lint` reported `0 issues` in every module. `make test` exited 0. `make integration` exited 0.

`go test -json -count=1` across every module: 132 passed, 0 failed. The same command with `-tags integration`: 140 passed, 0 failed. The 8 integration-tagged tests that are not in the unit run are the existing Postgres tests plus `TestDecisionsAreVersionedAuditedAndIsolated` and `TestHTTPDecisionsAllowDenyDriftAndIsolation`.

`services/policy` `go test -json -count=1 ./...`: 41 passed, 0 failed (39 in package policy, 2 in metrics). Detail: `services/policy/TEST-REPORT.md`.

## Evidence

- Matcher: `services/policy/mcp.go`, `services/policy/model.go`, `services/policy/mcp_test.go`, `services/policy/model_test.go`
- Versioning, team precedence, audit, cross-tenant: `services/store/decide.go`, `services/store/decision_integration_test.go`
- HTTP: `services/api/server.go`, `services/api/decision_integration_test.go`
- Local integration run printed `ok` for `services/store` (0.116s) and `services/api` (0.243s) under `make integration`
- GitHub Actions run `47619442875` on pull request #5, event `pull_request`, head `9c89aca032fec3c62cac6fec2d1b7cf40fab8bc1`: conclusion `success`. https://github.com/yansigit/agent-governance/actions/runs/47619442875
  - `format` success, https://github.com/yansigit/agent-governance/actions/runs/47619442875/job/145986965373
  - `lint` success, https://github.com/yansigit/agent-governance/actions/runs/47619442875/job/145986965316
  - `unit-tests` success, https://github.com/yansigit/agent-governance/actions/runs/47619442875/job/145986965061
  - `integration-tests` success, https://github.com/yansigit/agent-governance/actions/runs/47619442875/job/145986965279
  - `ci-gate` success, https://github.com/yansigit/agent-governance/actions/runs/47619442875/job/145987388595
- GitGuardian Security Checks on the same commit succeeded and reported no secrets: https://github.com/yansigit/agent-governance/runs/145986961634
- The docs commit that records these URLs does not, by itself, re-prove the Go tests.

## Honest negatives

- The endpoint agent does not call these routes, and nothing blocks a harness from launching an MCP server. That is the enforcement component.
- There is no per-tool allow inside an allowed server. The pin is the whole tool-list hash inventory already computes (name, description, input schema). One changed tool rug-pulls the server.
- There is no task-class routing document ("which model class for which task"). Model policy is allow/deny of ids and providers.
- Inventory reports do not contain model ids. The model API does not read a session table. The caller passes usage.
- Provider derivation misses ids that do not match the prefixes or a `provider/model` form. Those stay provider-empty and do not match a provider rule unless the caller sets `provider`.
- `hash_unobserved` is flagged, not blocked. A pinned server can be decided before its tool list exists.
- A disabled server is still decided. Skipping it is the caller's choice.
- `malformed_config` findings are not decisions.
- The endpoint route looks up the assignment and evaluates in a second transaction. A reassignment between them is decided as the assignment that was read.
- Teams remain a string on the endpoint. There is no group table.
- No console, no schema migration, no new audit columns. Decision search is the existing audit filter on action and target.

## Out of scope

Enforcement hooks, kill switch, console, installer, spend caps, and approvals. Those are other wave-2 components. This change does not edit their packages.
