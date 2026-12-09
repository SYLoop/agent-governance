# BUILD-REPORT

Package: `federation/` (GraphQL federation gateway, Apollo Router) and `auth/` (shared JWT verifier)
Design: `docs/design-graphql-federation-gateway.md` on branch `docs/gap-addons-2026-12-07`
Date: 2026-12-09

## What was built

- `federation/schemas/{governance,spend}.graphql`: Federation 2 subgraph schemas. `AgentEndpoint @key(fields: "id")` is the shared entity.
- `federation/governance`: gqlgen subgraph over the control-plane API (`/v1/tenants/{t}/endpoints`, `.../harnesses`, `.../audit`). Owns no data.
- `federation/spend`: gqlgen subgraph over the spend service (`/v1/rollups?group=endpoint`). Contributes `AgentEndpoint.spend`. Owns no data.
- `federation/cmd/federation edge`: JWT edge in front of the Apollo Router. `federation/router.yaml`: Router config (forwards `Authorization`, parser limits, introspection off).
- `federation/supergraph.yaml` + committed `supergraph.graphql`; `scripts/compose.sh` composes with Rover and fails on conflict or drift; `scripts/install-tools.sh` installs Router v2.5.0, Rover v1.1.0 and the supergraph v2.11.0 plugin, each pinned by SHA-256.
- `auth/`: RS256 verifier with cached JWKS, rotation refetch (rate-limited), fail-closed on provider outage, and HTTP middleware. Reused by the Auth0 add-on. `auth/cmd/devtoken` is a local stand-in issuer for tests and the e2e only.
- `federation/e2e/run.sh`: starts the real control plane (Postgres), the real spend service, both subgraphs, the Router and the edge; seeds data through the real APIs; asserts every scenario below; writes `federation/evidence/*.json`.
- CI: `federation_integration_test.go` (build tag `integration`) runs composition and the e2e inside the existing gated `integration-tests` job.
- `RUNBOOK.md`, `LATENCY.md`.

## Acceptance criteria

| Criterion | Evidence | Result |
|---|---|---|
| One federated query returns data from at least two subgraphs, captured as a real response | [`evidence/federated-admin.json`](evidence/federated-admin.json): `hostname`, `version`, `harnesses`, `auditEvents` from the governance subgraph (control plane + Postgres) and `spend` (`inputTokens: 120000`, `costUSD: "0.480000"`) from the spend subgraph, in one response | Met (two subgraphs; see deviations) |
| Composition runs in CI and fails the build on a schema conflict, shown by one conflicting change then reverted | `ab56e98` failed `integration-tests` on composition ([job 147963692344](https://github.com/SYProds/agent-governance/actions/runs/48204097180/job/147963692344)); reverted in `1b88bce` | Met |
| No token → rejected at the gateway | [`evidence/no-token.json`](evidence/no-token.json): HTTP 401, `UNAUTHENTICATED`; [`evidence/expired-token.json`](evidence/expired-token.json): 401 | Met |
| Valid token, wrong role for a subgraph field → rejected by that subgraph | [`evidence/viewer-audit-forbidden.json`](evidence/viewer-audit-forbidden.json): `viewer` token, `auditEvents` is `null` with `FORBIDDEN` from `service: governance`; hostname and spend still returned | Met |
| Subgraph outage: governance data still returned, behavior matches the runbook | [`evidence/spend-outage.json`](evidence/spend-outage.json): spend subgraph killed, endpoint data intact, `spend: null`, `SUBREQUEST_HTTP_ERROR` from `service: spend` (RUNBOOK: partial data). [`evidence/spend-recovered.json`](evidence/spend-recovered.json) after restart | Met |
| Latency note with measured numbers | [`LATENCY.md`](LATENCY.md), [`evidence/latency.json`](evidence/latency.json): federated p50 3.35 ms / p95 3.96 ms vs REST p50 1.32 ms / p95 1.52 ms (n=200, loopback) | Met |

Extra checks in the same run: [`evidence/other-tenant.json`](evidence/other-tenant.json) (admin token of another tenant sees `endpoints: []`), [`evidence/subgraph-bypass-no-token.json`](evidence/subgraph-bypass-no-token.json) (a subgraph called directly without a token returns 401). No token value is written to the evidence.

## Local verification (2026-12-09)

- `auth`: `go test ./...` ok (valid, wrong audience, wrong issuer, expired, forged key, `alg: none`, stripped signature, unknown `kid`, rotation, outage fail-closed, refetch rate limit, middleware 401s). golangci-lint v2.15.0: 0 issues.
- `federation`: `go test -tags integration ./...` ok (composition + e2e, all 8 scenarios PASS). golangci-lint v2.15.0: 0 issues. `make fmt-check` clean. `testrig` tests (workflow/parity checks) pass unchanged.
- Local conflict check: adding `hostname: Int!` to the spend schema fails composition with `FIELD_TYPE_MISMATCH` and `INVALID_FIELD_SHARING`.

## CI evidence

PR [#30](https://github.com/SYProds/agent-governance/pull/30).

| Commit | What | integration-tests |
|---|---|---|
| `ab56e98` | Intentional conflict: `AgentEndpoint.hostname: Int!` in the spend schema (`String!` in governance) | **failure**, as intended: [run 48204097180, job 147963692344](https://github.com/SYProds/agent-governance/actions/runs/48204097180/job/147963692344). Log: `--- FAIL: TestSupergraphComposes`, `FIELD_TYPE_MISMATCH: Type of field "AgentEndpoint.hostname" is incompatible across subgraphs`, `INVALID_FIELD_SHARING`, `supergraph composition failed: the subgraph schemas conflict` |
| `1b88bce` | Revert of the conflict | success |
| `3263b9b` | `GOWORK=off` go.sum fix (supply-chain) | **success**. All 12 product jobs passed in [run 48205490067](https://github.com/SYProds/agent-governance/actions/runs/48205490067). `ci-gate` fails only because of `gitguardian=failure`: `format=success lint=success unit-tests=success integration-tests=success install-e2e=success e2e=success live-rig=success perf-smoke=success user-journeys=success secret-scan=success supply-chain=success gitguardian=failure iac=success`. The GitGuardian app never reports on this repository; that is an external blocker tracked in [#28](https://github.com/SYProds/agent-governance/issues/28). |

## Deviations from the design (and why)

1. **Two subgraphs, not three.** The retrieval and data-platform APIs live in other repositories this build cannot read. The design forbids faking an upstream, so the second subgraph is the product's own spend service. Tracked in [#29](https://github.com/SYProds/agent-governance/issues/29).
2. **JWT validated in an edge process, not the Router.** Router JWT authentication and `limits.max_depth` fail with `license violation` without GraphOS (`APOLLO_KEY`), and the design rules out Apollo cloud. The edge uses the same `auth` package as the subgraphs; subgraphs still re-validate every request.
3. **Auth0 is not connected yet.** Tokens in tests come from `devtoken`, a local RS256 issuer with the same claim shape (`tenant_id`, `roles`) as the Auth0 design. Switching to Auth0 is configuration only (`AUTH_ISSUER`, `AUTH_AUDIENCE`, `AUTH_JWKS_URL`) and is blocked on the Auth0 tenant (a user step).
4. **Roles** use the product's RBAC (`admin`, `approver`, `viewer`, `auditor`, as in `contracts/rbac` and `console/access`), not `admin/writer/reader`.
5. **Not built:** container images, GHCR push and Argo CD/k3s deployment; persisted queries and subscriptions (phase 2 in the design).

## Known gaps

- `AgentEndpoint.spend` makes one rollup call per endpoint in a response (`shortcut:` comment in `spend/spend.resolvers.go`).
- Latency was measured on loopback only.
