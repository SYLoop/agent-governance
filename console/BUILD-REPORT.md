# BUILD-REPORT

Package: console
Component: WP0.5 component 8 — console MVP with RBAC
Date: 2026-12-06
Commit: implementation `e71586417d05a9ede473417580024cf37fd9ce11` on `wp05-console`. The CI links below are that commit. A later commit removes the test-fixture assignment GitGuardian flagged.

## What was built

A Go HTTP server in `console/` that signs people in with a local email and password and enforces the four `contracts/rbac` roles on the server. The UI is server-rendered HTML. The same checks sit on the JSON routes under `/api`.

A session cookie (`ag_session`, HttpOnly, SameSite=Lax, 12 hours) carries the account. Mutations need the matching CSRF token (`X-CSRF-Token` or the form field `csrf_token`). A request whose `X-Tenant-ID` header or `tenant_id` query does not match the session tenant is refused. A resource id that belongs to another tenant is not found. Lists do not include the other tenant's rows.

Pages, and who can change them:

| Page | Read | Change |
|---|---|---|
| Endpoints and harnesses | all four roles | none (enrolled by the control plane) |
| MCP servers and findings | all four roles | admin may ingest an inventory report |
| Policies | all four roles | admin creates a policy and appends a version |
| Approvals | all four roles | approver approves or denies; the decision is appended to the audit log |
| Audit search, chain verify, JSONL/CSV export | admin and auditor | the same two roles |
| Spend | all four roles | none |
| Kill switch | all four roles | admin engages or releases; the change is appended to the audit log |
| Accounts | none in the UI | admin may `POST /api/accounts` |

Admin is not a superuser. An admin cannot decide a hold. An approver cannot edit a policy, engage the kill switch, or open the audit log. A viewer cannot do those either. An unknown role is denied.

Endpoints, harnesses, policies, and the hash-chained audit log are the control-plane Postgres store. `services/store` gained `ListPolicies`, `GetPolicy`, and `ListPolicyVersions`. Those reads are additive. The control-plane HTTP API (`X-Tenant-ID` only, no user session) is unchanged.

MCP inventory rows, approval holds, and the kill switch stay in process memory, keyed by tenant. Main now evaluates MCP allowlists and keeps enforcement holds in local files on the endpoint. This process does not call those APIs, and the pages say so. Decisions and kill-switch changes still go through `AppendAudit` on the real chain.

Spend calls `contracts/spend.Reader` when one is passed in. `console/cmd/console` passes none. The page says this process has no ledger wired in, so amounts are not metered. The spend service on main keeps its own in-memory ledger.

OIDC is a settings struct (`CONSOLE_OIDC_ISSUER`, `CONSOLE_OIDC_CLIENT_ID`, `CONSOLE_OIDC_REDIRECT_URL`). `GET /api/auth/oidc` reports whether an issuer is set. `POST /api/auth/oidc/start` returns 501 and does not set a cookie. There is no client secret and no token exchange.

`console/cmd/console` listens on `CONSOLE_HTTP_ADDR` (default `127.0.0.1:8088`). It migrates the control-plane schema and `console_accounts`. Optional `CONSOLE_BOOTSTRAP_EMAIL` and `CONSOLE_BOOTSTRAP_PASSWORD` create the first admin. `CONSOLE_E2E_SEED=1` wipes that database and loads the browser fixture. Do not point it at a database you need to keep.

## Commands

Working directory: repository root. Toolchain: `go1.27.4 linux/amd64`, golangci-lint `2.15.0`, Node `v22.23.5`, Playwright `@playwright/test` `1.65.2`, PostgreSQL 16.15 (local) and `postgres:16` in CI.

```sh
make fmt-check
make lint
make test
GOVERNANCE_TEST_DATABASE_URL=postgres://governance:governance@127.0.0.1:5432/governance?sslmode=disable make integration
GOVERNANCE_TEST_DATABASE_URL=postgres://governance:governance@127.0.0.1:5432/governance?sslmode=disable make e2e
```

The database user and password are the ephemeral CI database already written in `.github/workflows/ci.yml` and the root README. `make e2e` runs `npm ci`, installs Playwright's Chromium, and wipes that database.

`make test` does not pass `-tags integration`. `make integration` does, and it exits 1 when the database URL is unset. `make ci` is still format, lint, and unit tests. The browser job is separate and `ci-gate` requires it.

## Test results

`make fmt-check` printed nothing and exited 0. `make lint` reported `0 issues` in every module, including `console`.

`make test` (counted with `go test -count=1 -json ./...` per module): 192 passed, 0 failed, 0 skipped. The console module is 90 of those.

`make integration` (same count with `-tags integration`): 273 passed, 0 failed, 0 skipped. The console module is 165 of those, which includes its unit tests plus the Postgres tests.

`make e2e`: the first run failed 1 test and did not start the other 2, because `getByText('unlisted-fs')` matched four cells on a page that did show the server. The locator was narrowed to the servers table. The rerun passed 3, failed 0.

Detail: `console/TEST-REPORT.md`. Screenshots: `console/reports/screenshots/`.

## Evidence

- Role matrix: `console/access/access.go`, `console/access/access_test.go` `TestEveryRolePermissionPair`
- HTTP allow and deny for every route: `console/server_test.go` `TestRoleMatrixAllowedAndDenied`, `console/integration_test.go` `TestIntegrationRoleMatrix`
- Cross-tenant: `TestCrossTenantDenied`, `TestIntegrationCrossTenantTamperAndExport`
- Tampered chain: `TestTamperedChainFailsVerification`, `TestIntegrationHTMLShowsTamper`, screenshot `reports/screenshots/auditor-tampered.png`
- Browser walkthrough: `console/e2e/tests/walkthrough.spec.ts`
- CI job `e2e` and the `ci-gate` dependency: `.github/workflows/ci.yml`. `testrig/workflow_test.go` requires that job and `make e2e`.
- GitHub Actions run `47620866413` on pull request #7, event `pull_request`, head `e71586417d05a9ede473417580024cf37fd9ce11`: conclusion `success`. https://github.com/yansigit/agent-governance/actions/runs/47620866413
  - `format` success, https://github.com/yansigit/agent-governance/actions/runs/47620866413/job/145991407933
  - `lint` success, https://github.com/yansigit/agent-governance/actions/runs/47620866413/job/145991408079
  - `unit-tests` success, https://github.com/yansigit/agent-governance/actions/runs/47620866413/job/145991408100
  - `integration-tests` success, https://github.com/yansigit/agent-governance/actions/runs/47620866413/job/145991408095
  - `e2e` success, https://github.com/yansigit/agent-governance/actions/runs/47620866413/job/145991408122
  - `ci-gate` success, https://github.com/yansigit/agent-governance/actions/runs/47620866413/job/145991948178
- GitGuardian Security Checks on that commit were `neutral`, not success: https://github.com/yansigit/agent-governance/runs/145991414502. It flagged the test assignment of a fixture login in `console/server_test.go` and its use in `console/integration_test.go`. That string never authenticated to a real system. The follow-up commit deletes the assignment. The earlier commit still contains the fixture. Nothing was rotated, because there is no service credential to revoke.

## Honest negatives

- Sessions live in the console process. A restart signs everyone out. There is no session table.
- MCP servers, findings, approval holds, and the kill switch are memory in that same process. They are not durable, and they are not the control-plane registry. The pages say this.
- The kill switch does not stop a machine. No endpoint channel for it is on main.
- The approvals queue is not fed by endpoint enforcement. Enforcement holds are local files on the machine. A decision here is an audit row plus an in-memory status. It does not release a file hold.
- Spend amounts are not metered in this process. `contracts/spend.Reader` is optional and unwired. The spend service on main is a separate in-memory ledger.
- OIDC does not exchange a token. Setting the issuer only changes the sentence on the login page.
- `console_accounts` has no row level security. Login looks up the email before the tenant is known. The email is unique across tenants.
- An approval decision is written in memory and then appended to the audit log. Those two writes are not one database transaction. A crash between them can leave a decision that was not audited.
- The control-plane HTTP API still authenticates with `X-Tenant-ID` only. User RBAC is the console boundary, not that API.
- There is no SIEM export, no enrolment token, and no mTLS.
- Redis, NATS, and Helm are not part of this package.
- `go test ./...` at the repository root still fails because of `go.work`. Use `make test`.
- The race detector is not in CI.
- The browser suite signs in as admin, approver, and auditor. It does not sign in as viewer. Viewer denial is covered by the HTTP tests, including the HTML audit page.

## Out of scope

The installer and the kill-switch channel to endpoints are not on main. Endpoint enforcement, the MCP allowlist, and the spend ledger are on main and are not driven by this process. The control-plane service API was not given user sessions.
