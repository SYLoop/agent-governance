# TEST-REPORT

Package: console
Component: WP0.5 component 8 — console MVP with RBAC
Date: 2026-12-06
Commit: implementation `e71586417d05a9ede473417580024cf37fd9ce11` on `wp05-console`. The CI links below are that commit. A later commit removes the test-fixture assignment GitGuardian flagged.

## Scope

This report covers the console module, the additive policy reads in `services/store`, the CI job that runs the browser tests, and the workspace fmt/lint/test run on this branch. It does not re-prove the control-plane design rows in `services/COMPLETION-REPORT.md`.

## Commands

Working directory: repository root unless noted. Toolchain: `go1.27.4 linux/amd64`, golangci-lint `2.15.0`, Node `v22.23.5`, Playwright `1.65.2`, PostgreSQL 16.15 local.

```sh
make fmt-check
make lint
make test
GOVERNANCE_TEST_DATABASE_URL=postgres://governance:governance@127.0.0.1:5432/governance?sslmode=disable make integration
GOVERNANCE_TEST_DATABASE_URL=postgres://governance:governance@127.0.0.1:5432/governance?sslmode=disable make e2e
```

Pass/fail counts below come from `go test -count=1 -json ./...` per module (and the same with `-tags integration`), not from a cached `ok` line. The database URL is the ephemeral CI database in `.github/workflows/ci.yml`.

## Unit tests

`make test`: 192 passed, 0 failed, 0 skipped, across every module in `go.work`.

Console module, `cd console && go test -count=1 -json ./...`: 90 passed, 0 failed.

What they assert:

- `console/access` `TestEveryRolePermissionPair` checks all four roles against all 14 permissions, both the allowed and the denied side. Admin is denied `approval.decide`. Approver and viewer are denied audit read, verify, and export. Unknown role and unknown permission are denied (`TestUnknownRoleAndPermissionDenied`).
- `console/accounts` checks bcrypt create/authenticate, the same error for an unknown email and a wrong password, a short password, a bad role, and a duplicate email. Tests set `HashCost` to `bcrypt.MinCost`.
- `TestHTTPCoversEveryPermission` fails if a permission has no route.
- `TestRoleMatrixAllowedAndDenied` logs in as each role and calls every route. The allowed status is the one the route returns. A denied call is 403 and the body names the permission.
- Unauthenticated `/api` calls are 401. A mutation without the CSRF token is 403 and the body says `csrf`.
- `TestCrossTenantDenied` refuses a mismatched `X-Tenant-ID` and `tenant_id`, returns 404 for the other tenant's endpoint, and does not leak `beta-only-host` or `beta-secret-mcp`.
- Login returns the same 401 body for an unknown email and a wrong password. Logout makes the cookie 401. `POST /api/auth/oidc/start` is 501 and sets no cookie.
- An approver decision appends `approval.decide`. A viewer who then opens `/audit` gets 403 naming `audit.read`.
- `TestTamperedChainFailsVerification` rewrites one payload in the in-memory chain. Verify and export return 409.
- Spend with a nil reader says this process has no ledger and amounts are not metered. A fake reader is called with the session tenant and the spent amount is returned.
- `TestHTMLWalkthrough` signs in through the HTML form, sees the Alpha workstation and the grok harness, does not see the Beta host, and sees the spend gap note.
- Export JSONL for Alpha does not contain the Beta tenant id.

## Integration tests

`make integration`: 273 passed, 0 failed, 0 skipped. That command re-runs the unit tests with `-tags integration` and adds the Postgres tests. Console module under that tag: 165 passed, 0 failed (the 90 unit tests plus the Postgres tests and their subtests).

`TestIntegrationRoleMatrix` is the same route matrix as the unit test, against Postgres, row level security, and `console_accounts`.

`TestIntegrationCrossTenantTamperAndExport` checks the Alpha inventory, refuses the Beta tenant header, 404s the Beta endpoint, exports CSV, disables `audit_log_append_only`, rewrites Alpha `chain_seq` 1, and expects verify to return 409. The Beta chain still verifies. The trigger is re-enabled with `defer`.

`TestIntegrationHTMLShowsTamper` renders `Chain verified` and, after the same rewrite, `Verification failed` with HTTP 409.

The control-plane modules' Postgres tests also ran in this workspace count (services/api 4, services/store 6). They were not changed except for the additive policy list/get methods, which the console integration tests call.

## End-to-end tests

`make e2e` starts `console/cmd/console` with `CONSOLE_E2E_SEED=1` on `127.0.0.1:8765`, wipes the database, and runs `console/e2e/tests/walkthrough.spec.ts` in Chromium, one worker, serial.

First run, before the locator fix: 1 failed, 2 did not run.

```text
Error: expect(locator).toBeVisible() failed
Locator: getByText('unlisted-fs')
strict mode violation: getByText('unlisted-fs') resolved to 4 elements
1 failed
  tests/walkthrough.spec.ts:46:1 › admin inventory, policy, kill switch, and spend
2 did not run
```

The page had the server. The assertion was too broad. It was narrowed to `#mcp-servers`. Rerun:

```text
✓ admin inventory, policy, kill switch, and spend (823ms)
✓ approver denies a hold and cannot edit policy or the kill switch (364ms)
✓ auditor searches, verifies, exports, then sees a tampered chain fail (900ms)
3 passed (3.5s)
```

3 passed, 0 failed.

The admin test signs in, screenshots inventory (1280×800 and 390×800), refuses `X-Tenant-ID` of the Beta tenant with 403, opens MCP findings, saves policy version 2 (`force-push`), engages the kill switch, and reads the spend gap note. The approver denies the hold with the note `not in prod`, and policy create and kill-switch POST return 403 with the CSRF token sent (so the denial is the role, not a missing token). The auditor searches `approval.decide`, sees `Chain verified`, downloads JSONL that contains that action and not the Beta tenant id, then `go run ./e2e/tamper` rewrites Alpha chain sequence 1 and the page shows `Verification failed`.

Screenshots committed under `console/reports/screenshots/`:

- `login.png`
- `admin-inventory.png`
- `admin-inventory-mobile.png`
- `admin-mcp.png`
- `admin-policy.png`
- `admin-kill.png`
- `admin-spend.png`
- `approver-queue.png`
- `auditor-verified.png`
- `auditor-tampered.png`

`console/e2e/seed.json` holds the fixture login and is gitignored. The value is `seed.Password`, built from separate pieces in source. It is a fixture.

## Live tests

None. No cloud account, hosted IdP, or device. OIDC is not exchanged against a real issuer. That is untested beyond the 501 response.

## User-perspective tests

Walked in Chromium as the seeded people:

- Admin sees Alpha's workstation and grok 1.2.0, not Beta's host. They add policy version 2, engage the kill switch, and read that machines are not stopped and that spend is not metered.
- Approver denies "terraform destroy in prod" with note "not in prod". The policy form and the kill-switch buttons are absent. The API posts are 403.
- Auditor finds the decision, verifies the chain, exports JSONL, then sees verification fail after the payload is rewritten to `{"tampered":true}`.

A viewer was not signed in through the browser. `TestHTMLWalkthrough` requests `/audit` as a viewer and gets 403 naming `audit.read`.

## Performance

No performance claim. The browser tests finished in 3.5s after the server was up. Server startup is dominated by `go run` compile on a cold cache, which the Playwright webServer timeout allows 180s for.

## Failures and negatives

- The first `make e2e` failed, as quoted above. The rerun after the locator change passed. The failure was the test, and the page under it was already showing the MCP server.
- Viewer has no browser walkthrough.
- No browser test signs in as the Beta admin and looks at Beta's own inventory. Cross-tenant coverage is the Alpha session being denied the Beta tenant id, and the Alpha pages not containing `beta-only-host`.
- No browser screenshot of the 403 HTML page. The 403 is an API assertion in the admin test and an HTML assertion in `TestHTMLWalkthrough`.
- Sessions, MCP rows, holds, and the kill switch are not restarted and checked. A process restart drops them. That is not tested as a crash recovery case.
- The decision-then-audit gap (crash between the two writes) is not tested.
- OIDC is not tested against an issuer.
- `console_accounts` without RLS is not attacked beyond the login lookup. A signed-in session still cannot read another tenant's control-plane rows; those tables have RLS and the console sets the tenant on each query.
- The race detector did not run.
- GitGuardian on `e715864` flagged a unit-test fixture login assigned to a variable named `password`. The check was `neutral`. The follow-up commit removes that assignment. The string remains in the earlier commit. It is not a service credential.

## CI

GitHub Actions run `47620866413` on pull request #7, head `e71586417d05a9ede473417580024cf37fd9ce11`: https://github.com/yansigit/agent-governance/actions/runs/47620866413

- `format` success, https://github.com/yansigit/agent-governance/actions/runs/47620866413/job/145991407933
- `lint` success, https://github.com/yansigit/agent-governance/actions/runs/47620866413/job/145991408079
- `unit-tests` success, https://github.com/yansigit/agent-governance/actions/runs/47620866413/job/145991408100
- `integration-tests` success, https://github.com/yansigit/agent-governance/actions/runs/47620866413/job/145991408095
- `e2e` success, https://github.com/yansigit/agent-governance/actions/runs/47620866413/job/145991408122
- `ci-gate` success, https://github.com/yansigit/agent-governance/actions/runs/47620866413/job/145991948178
- GitGuardian Security Checks `neutral`, https://github.com/yansigit/agent-governance/runs/145991414502

## Evidence

Local command results on 2026-12-06:

- `make fmt-check` exit 0
- `make lint` exit 0, `0 issues` in all 16 modules
- unit JSON count: `unit TOTAL pass=192 fail=0 skip=0`
- integration JSON count: `integration TOTAL pass=273 fail=0 skip=0`
- console unit: pass=90. console with `-tags integration`: pass=165
- e2e rerun: `3 passed (3.5s)`

Screenshots are the files listed under End-to-end tests. The tampered screenshot shows sequence 1 payload `{"tampered":true}` and the banner `Verification failed`.

The CI run URL and per-job links are in the CI section above. That run is the implementation commit. The fixture-cleanup commit is later and does not, by itself, replace that run.
