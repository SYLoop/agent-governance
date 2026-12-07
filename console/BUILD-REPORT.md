# BUILD-REPORT

Package: console
Component: WP0.5 component 8 — console, now calling spend, policy, audit, and the kill switch
Date: 2026-12-07
Branch: `wp05-console-wiring`. The earlier console MVP CI run is pull request #7, Actions run `47620866413`. This report is the local result of the wiring. CI links for this branch belong on the pull request once that run finishes.

## What was built

The console is still a Go HTTP server with server-rendered HTML, a session cookie (`ag_session`), CSRF, and the four `contracts/rbac` roles enforced on the server. This branch points that server at the real spend service and the real control plane.

`CONSOLE_SPEND_URL` and `CONSOLE_CONTROL_URL` are read by `console/cmd/console`. Compose and the Helm chart set both to the API service. That process mounts `spend.Handler`, including `PATCH /v1/budgets/{id}`, so the console reads the same ledger the journeys post to. `services/spend/cmd/spend` serves that same handler on its own port, with the example price table when `SPEND_PRICING_FILE` is unset. Compose does not start a second ledger. When `CONSOLE_E2E_SEED=1` and both URLs are empty, the process mounts the ledger on the control-plane handler at `127.0.0.1:8767` and points both URLs there.

What an operator can do, with the permission checked before the upstream call:

| Page | Read | Change |
|---|---|---|
| Endpoints and harnesses | all four roles | none |
| MCP inventory | all four roles | admin may ingest a report. This page is still the in-memory catalog, not the allowlist |
| Policies | all four roles | admin saves a version. The form can set the MCP allowlist and the model policy on that document |
| Approvals | all four roles | approver only. Still the in-memory queue |
| Audit | admin and auditor | the same two. `policy.decide.mcp` and `policy.decide.model` rows show effect and reason |
| Spend | all four roles | admin sets or edits a cap (`spend.write`) |
| Kill switch | all four roles | admin, and only after a confirmation step when the control plane is configured |
| Accounts | none in the UI | admin may `POST /api/accounts` |

Spend reads `GET /v1/rollups` for the current UTC month, grouped by harness (agent) and by team, and `GET /v1/budgets`. Caps are `POST /v1/budgets` and `PATCH /v1/budgets/{id}`. The tenant id is the session tenant. A viewer can read and cannot post.

The MCP allowlist and the model policy are fields on the policy document the control plane already stores (`document.mcp`, `document.models`). The console did not add an allowlist endpoint. Create and new-version, HTML and JSON, call `policy.Validate`.

Enforcement decisions are the rows `DecideMCP` and `DecideModels` already append (`policy.decide.mcp`, `policy.decide.model`). The audit table adds a Decision column. `allow` and `allowed` display as allowed. `deny` and `blocked` display as blocked. The reason is the audit payload's `reason`.

The kill switch, when `CONSOLE_CONTROL_URL` is set, calls `POST /v1/tenants/{id}/kills`, `GET .../kills`, and `POST .../kills/{id}/release`. Scopes in the form are fleet (`tenant`), team (`team`), and agent (`endpoint`). The first submit renders a confirmation and does not call the API. The second submit, `confirmed=yes` or JSON `confirmed: true`, does. A denied role is 403 before that check. The control plane audits the engage and the release, so the console does not append a second row. When the URL is unset, the old in-memory catalog switch remains, without the confirmation step, so the existing role matrix still has a live kill route.

`spend.write` is admin only. It is the fifteenth permission. Admin is still not a superuser.

APIs added because the console had no way to express them:

- `PATCH /v1/budgets/{id}` on the spend service. It changes `cap_usd` and, when sent, `warn_percent`. Scope, period, and scope id stay put. The next decision uses the new cap.
- Kill scope `team` on the control plane. `contracts/control.ParseScope` accepts it. The schema check allows it, including databases created before this branch. `ControlView` returns the block only to endpoints whose `team_id` matches. The endpoint agent treats that block like an endpoint block. An empty team still stores the switch.
- `GET /healthz` on the spend handler, and `services/spend/cmd/spend`. The control plane does not forward `/healthz` to the ledger. That route is not a console feature.

## Commands

Working directory: repository root. Toolchain: `go1.27.4 linux/amd64`, golangci-lint `2.15.0`, Node `v22.23.5`, Playwright `@playwright/test` `1.65.2`, PostgreSQL 16 local.

```sh
make fmt-check
make lint
make test
GOVERNANCE_TEST_DATABASE_URL=postgres://governance:governance@127.0.0.1:5432/governance?sslmode=disable make integration
GOVERNANCE_TEST_DATABASE_URL=postgres://governance:governance@127.0.0.1:5432/governance?sslmode=disable make e2e
```

The database user and password are the ephemeral CI database already written in `.github/workflows/ci.yml`. `make e2e` wipes that database. Test logins are built from separate string pieces in `console/seed` and `console/server_test.go`. No new password literal was added.

## Test results

Counts are `go test -count=1 -json` pass events that name a test, including subtests, on 2026-12-07.

`make fmt-check` exited 0. `make lint` exited 0. golangci-lint `2.15.0` reported `0 issues` in every module, with `--build-tags integration`.

`make test`: 382 passed, 0 failed, 0 skipped. The console module is 98 of those.

`make integration`: 482 passed, 0 failed, 0 skipped. The console module is 178 of those. That includes `TestIntegrationConsoleDrivesRealServices`, which talks to `api.NewServer` and `spend.Handler` on the same Postgres database.

`make e2e`: 8 passed, 0 failed. Five are `console/e2e/tests/console-wiring.spec.ts`. Three are the existing walkthrough, updated for the connected spend page and the two-step fleet kill.

Detail: `console/TEST-REPORT.md`.

## Evidence

- Spend client and handlers: `console/clients.go`, `console/api.go`
- Permission: `console/access/access.go` `SpendWrite`
- Policy form and kill confirmation: `console/pages.go`, `console/web/pages.html`
- Unit: `console/wiring_test.go`
- Postgres: `console/integration_test.go` `TestIntegrationConsoleDrivesRealServices`
- Browser: `console/e2e/tests/console-wiring.spec.ts`, `console/e2e/tests/walkthrough.spec.ts`
- Spend edit: `services/spend/handler.go` `PATCH /v1/budgets/{id}`
- Team kill: `contracts/control/control.go`, `services/store/kill.go`, `services/store/schema.sql`, `endpoint/agent/runtime/agent.go`

## Honest negatives

- The spend ledger is in memory inside the API process. A restart drops usage and caps. Helm points the console at that API; it does not run a second spend pod.
- The kill switch reaches the control plane, which delivers it to endpoint agents. This console does not itself stop a process. Confirmation is a console step. The control-plane body has no confirm field.
- When `CONSOLE_CONTROL_URL` is empty, the kill page is still the in-memory catalog and does not ask for confirmation. Compose and the e2e seed set the URL.
- MCP inventory is still the catalog. The allowlist is the policy document, edited on the policy page.
- Tool-call `Evaluate` is not audited. Only MCP and model decisions show an effect and a reason.
- The approvals queue is still memory and is not fed by endpoint file holds.
- OIDC `POST /api/auth/oidc/start` is still 501.
- Sessions live in the console process.
- `console_accounts` has no row level security.
- An approval decision is still written in memory and then appended to the audit log, not in one transaction.
- The control-plane HTTP API still authenticates with `X-Tenant-ID` and an optional `X-Actor`. User RBAC is the console boundary.
- The race detector is not in CI.
- `go test ./...` at the repository root still fails because of `go.work`. Use `make test`.

## Out of scope

A spend Deployment in the Helm chart. A durable spend ledger. OIDC token exchange. Feeding the approvals queue from endpoint holds. Auditing tool-call `Evaluate`.
