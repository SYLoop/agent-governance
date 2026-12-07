# TEST-REPORT

Package: console
Component: WP0.5 component 8 — console wired to spend, MCP allowlist, model policy, enforcement audit, and the kill switch
Date: 2026-12-07
Branch: `wp05-console-wiring`

## Scope

Console unit tests, the console Postgres test that drives the real control-plane and spend handlers, the browser suite, and the workspace fmt/lint/test run on this branch. The earlier console MVP numbers (192 unit, 90 console, 3 browser tests) are the pull request #7 report. This file replaces them for this branch.

## Commands

Working directory: repository root. Toolchain: `go1.27.4 linux/amd64`, golangci-lint `2.15.0`, Node `v22.23.5`, Playwright `1.65.2`, PostgreSQL 16 local.

```sh
make fmt-check
make lint
make test
GOVERNANCE_TEST_DATABASE_URL=postgres://governance:governance@127.0.0.1:5432/governance?sslmode=disable make integration
GOVERNANCE_TEST_DATABASE_URL=postgres://governance:governance@127.0.0.1:5432/governance?sslmode=disable make e2e
```

Pass counts are `go test -count=1 -json` events with `Action=pass` and a test name, including subtests. The database URL is the ephemeral CI database in `.github/workflows/ci.yml`.

## Unit tests

`make test`: 382 passed, 0 failed, 0 skipped.

Console module, `cd console && go test -count=1 -json ./...`: 98 passed, 0 failed.

What the new tests assert:

- `TestEveryRolePermissionPair` covers 15 permissions. `spend.write` is admin only.
- `TestHTTPCoversEveryPermission` includes `POST /api/spend/budgets`, which returns 201 against a real `spend.Handler`.
- `TestSpendDisconnectedAndConnected` builds a server with no URL. The page still says amounts are not metered. A `contracts/spend.Reader` is used only when no URL is set.
- `TestSpendRoundTripAgainstTheLedger` posts usage to the spend handler, then reads harness `grok` and team `platform` at `0.005000`, creates a cap, and patches it to `12.500000`. A viewer POST is 403 naming `spend.write`.
- `TestPolicyFormStoresMCPAndModels` posts the HTML version form with the allowlist and model rule and sees `npx allowed-fs` and `example-fast`. A command plus a URL is 400.
- `TestAuditShowsEnforcementDecision` appends a `policy.decide.mcp` payload and the JSON and HTML audit views show `blocked, allowed` and `unknown, allow`.
- `TestKillConfirmCallsTheControlPlane` posts without `confirmed` and the upstream is not called (400, `confirmation required`). The HTML review renders `Confirm engage of the fleet kill switch` and still does not call. The confirmed JSON post sends scope `team`, scope id `platform`, the reason, `X-Tenant-ID`, and `X-Actor`. An approver is 403 and the upstream count stays 1.
- `TestHTMLWalkthrough` sees `Spend service connected.` and `Set a cap` instead of the old gap note.

`services/spend` unit tests cover `UpdateBudget`. `services/api` and `services/store` integration tests cover a team kill that stops only that team's endpoint. Those are not console tests. They passed in the same `make integration` run.

## Integration tests

`make integration`: 482 passed, 0 failed, 0 skipped. Console module: 178 passed, 0 failed.

`TestIntegrationConsoleDrivesRealServices` seeds Postgres, serves `api.NewServer` and `spend.Handler`, and points the console at both. It then:

- ingests 5000 input tokens of `example-fast` and reads `grok`, `platform`, and `0.005000` from `GET /api/spend`
- creates a team cap and patches it to `12.500000`
- stores an MCP allowlist and a model rule through `POST /api/policies/{id}/versions` and sees them on the policy page
- posts `POST /v1/tenants/{id}/policies/{id}/decisions/mcp` to the control plane for `npx allowed-fs` and an unknown server, then reads allowed, blocked, and `unknown` from `GET /api/audit`
- posts a kill without `confirmed` and asserts the control plane still lists `[]`
- engages team `platform`, the enrolled endpoint, and the fleet, then releases all three
- signs in as approver and gets 403 on `POST /api/spend/budgets` and `POST /api/kill-switch` even with `confirmed: true`

`TestIntegrationRoleMatrix` still uses the catalog kill route, because that server has a spend URL and no control URL. The kill body has no `confirmed` field and expects 200.

The first integration run of `services/api` failed `TestTeamKillIsScopedToTheTeam` and the older kill tests with HTTP 500 on `ControlView`. The team predicate compared `endpoints.id` (uuid) to the text parameter already bound by `scope_id`. The query now casts `$2::uuid`. The rerun passed.

## End-to-end tests

`make e2e` starts `console/cmd/console` with `CONSOLE_E2E_SEED=1` on `127.0.0.1:8765`. That process mounts the spend handler on the control-plane handler at `127.0.0.1:8767` and points both console URLs there. Playwright runs one worker. `console-wiring.spec.ts` is alphabetical before `walkthrough.spec.ts`, so the wiring finishes before the auditor tampers the chain.

First run: 2 failed, 6 did not run. `getByLabel('Budget scope')` inside `#spend-new-cap` never resolved, and the walkthrough version heading matched both Version 1 and Version 2. The spend assertion now uses the combobox and textbox roles. The walkthrough asserts the version card that contains `force-push`.

Rerun:

```text
✓ spend rollup, cap, and cap edit (416ms)
✓ mcp allowlist and model policy (426ms)
✓ enforcement decisions show allowed and blocked in audit (219ms)
✓ kill switch for team, agent, and fleet requires confirmation (1.1s)
✓ approver is denied spend writes and the kill switch (209ms)
✓ admin inventory, policy, kill switch, and spend (966ms)
✓ approver denies a hold and cannot edit policy or the kill switch (359ms)
✓ auditor searches, verifies, exports, then sees a tampered chain fail (971ms)
8 passed (6.1s)
```

8 passed, 0 failed.

Coverage in `console-wiring.spec.ts`:

1. Spend. The admin sees harness `grok` and team `platform` at `0.005000`, saves a team cap of `10.000000`, and edits it to `12.500000`.
2. MCP allowlist and model policy. On policy `guard`, the admin enables the allowlist with command `npx allowed-fs` and a model rule for harness `grok`, model `example-fast`, effect allow. The saved version renders both.
3. Enforcement. The test posts two MCP servers to the real control plane (`npx allowed-fs` and `npx unknown-tool`, version 0). The audit page for `policy.decide.mcp` shows allowed, blocked, `allow`, and `unknown`.
4. Kill switch. A JSON post with `confirmed: false` is 400 and the page stays clear. The UI then engages and releases team `platform`, the seeded endpoint (agent), and the fleet. Each engage shows the confirm sentence, including `Confirm engage of the fleet kill switch`, and the state banner flips. The test releases the fleet so the walkthrough can engage it again.
5. RBAC denied. The approver's `POST /api/spend/budgets`, `POST /api/kill-switch` with `confirmed: true`, and `POST /api/policies` are 403 with the CSRF token sent.

The walkthrough still signs in as admin, approver, and auditor. The admin confirms a fleet kill and sees `Spend service connected.` and the platform team. The approver still gets 403 on policy create and the kill switch. The auditor still searches, verifies, exports, and sees the tampered chain fail. That tamper runs after the wiring file, so the decision rows are appended while the chain is intact.

## Live tests

None. No cloud account, hosted IdP, or device. OIDC is not exchanged against a real issuer.

## User-perspective tests

Walked in Chromium as the seeded people, against the real spend handler and the real control plane:

- Admin reads agent and team spend, sets a cap, edits the cap, saves an MCP allowlist and a model rule, sees an allowed and a blocked MCP decision in the audit table, and engages then releases a team switch, an agent switch, and the fleet switch, each after a confirmation page.
- Approver cannot save a policy and cannot post a cap or a kill. The kill post includes `confirmed: true`, so the refusal is the role.
- Auditor still finds `approval.decide`, verifies, exports, and sees verification fail after the tamper.

A viewer was not signed in through the browser. The HTTP test denies `spend.write` for the viewer.

## Performance

No performance claim. The browser file finished in 6.1s after the server was up.

## Failures and negatives

- The first browser run failed, as quoted above. The rerun passed. Both failures were locators. The pages under them were already rendering the data.
- The first control-view integration run failed until the uuid cast. The rerun passed.
- Viewer has no browser walkthrough of the new pages.
- Helm was not installed. The chart sets `CONSOLE_SPEND_URL` to the API service, the same URL as `CONSOLE_CONTROL_URL`.
- The in-memory spend ledger was not restarted to prove data loss.
- Tool-call `Evaluate` still has no audit row to show.
- OIDC was not tested against an issuer.
- The race detector did not run.

## CI

Not claimed here. The pull request run is the record for this branch. The previous console run remains https://github.com/yansigit/agent-governance/actions/runs/47620866413 on pull request #7.

## Evidence

Local command results on 2026-12-07:

- `make fmt-check` exit 0
- `make lint` exit 0, `0 issues` in every module
- `make test` 382 passed
- `make integration` 482 passed
- `make e2e` 8 passed
