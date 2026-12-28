# TEST-REPORT

Package: `services/spend` and `contracts/spend`
Component: WP0.5 component 6 — spend tracking and budget caps
Date: 2026-12-06
Commit: branch `wp05-spend-tracking`, rebased onto main after PRs #3 and #4

## Scope

Unit tests for pricing, period windows, idempotent usage ingest, budget thresholds, period reset, tenant isolation, the HTTP decision API, `contracts/spend.Recorder` / `Reader`, and `contracts/audit.Writer`. One Postgres test appends those events onto the control-plane hash chain. Live accounting against a model provider is out of scope.

## Commands

Repository root. `go version go1.27.4 linux/amd64`. golangci-lint `2.15.0`.

```sh
make ci
GOVERNANCE_TEST_DATABASE_URL=postgres://governance:governance@127.0.0.1:5432/governance?sslmode=disable make integration
```

`make ci` is `make fmt-check`, then `make lint` (golangci-lint `--build-tags integration`), then `make test`. `make integration` runs `go test -tags integration -count=1` in every module. The race detector was not re-run on this rebase.

These failed before the final run. They are recorded under Failures and negatives, not repeated as the result.

```sh
# before implementation files existed
(cd contracts/spend && go test ./...)
(cd services/spend && go test ./...)

# first lint, after implementation
(cd services/spend && golangci-lint run ./...)
```

## Unit tests

`go test -json -count=1` pass/fail counts are test events, including subtests.

| Module | Pass | Fail | What they assert |
|---|---|---|---|
| `contracts/spend` | 17 | 0 | Control-plane unmetered event keeps an empty amount; valid API-key and unmetered usage events; rejected empty ids, zero time, bad metering, negative tokens; stable decision and reason tokens; decision query requires tenant and time |
| `services/spend` | 34 | 0 | Example pricing file has no secret-shaped strings; exact micro-dollar quote; sub-micro truncation; rejected price tables; UTC day/week/month windows including the month and Monday boundaries |

Threshold and ledger cases inside `services/spend` (all passed):

- `TestThresholdEdges` at 79.9%, 80%, 99.9%, 100%, and over a $0.01 cap (7990, 8000, 9990, 10000, 10001 input tokens at $1 per million). Warning and hold audit counts match, and a second `Decide` does not emit again.
- `TestCrossingEmitsWarningOnceThenHoldOnce` walks 79.9 → 80 → 99.9 → 100 → over.
- `TestJumpOverCapEmitsWarningAndHold` emits both events from a single jump to 150%.
- `TestDuplicateEventsAreIdempotent` and `TestConcurrentIngestAndDuplicates` (50 unique events plus 50 copies of one event).
- `TestConcurrentThresholdEmitsWarningOnce` (30 goroutines crossing 80%).
- `TestPeriodRolloverResetsCap` (December hold, February allow, late December event stays in December, one reset).
- `TestCrossTenantIsolation` (same event id in two tenants; a third tenant stays at zero; list and rollup do not leak).
- `TestScopesDimensionsAndAlias` (`cursor` stored as `grok`; a harness budget applies across users).
- `TestUnmeteredDoesNotConsumeCapAndUnpricedIsRejected`.
- `TestOverrideLiftsHoldForThisPeriodOnly` (cross-tenant override is not found; February is held again).
- `TestMostRestrictiveBudgetWins`, `TestUnknownHarnessRejected`, `TestEmitterFailureRollsBack`, `TestRollupGroups`.
- `TestRecordAndStatusUseControlPlaneContract`: `Record` of a metered `cursor` event warns at 80%, a repeat does not double-count, an opaque harness instance id is accepted, an unmetered amount is rejected, and another tenant's `Status` is not found.
- `TestWriterEmitterUsesAuditWriter`: `contracts/audit.Writer` receives a JSON object for `spend.usage_recorded`. A writer error rolls the ledger back.

`gofmt -l` on the new Go files was empty after formatting. golangci-lint v2.15.0 reported `0 issues` in `contracts/spend` and `services/spend` on the final run.

`go test -race -count=1 ./...` exited 0 in `services/spend` on the final tree (2026-12-28), and `go test -tags integration -race -count=1 ./...` also passed against a local PostgreSQL 18 test database. CI does not pass `-race`.

## Integration tests

`TestHTTPSpendFlow` and `TestHTTPConcurrentTenants` run the JSON handler on `httptest.Server`. They are part of the 34 unit-test events above. The flow posts a user budget, checks 79.9% allow and 80% warn, repeats an event id, rejects a conflicting payload with HTTP 409, reaches a hold at 100%, grants an override, checks a second tenant with the same event id, lists budgets and rollups for one tenant, and checks that February spend is zero. The concurrent test posts 20 events for each of two tenants and expects $0.000060 in each. Those HTTP tests do not call the network.

`TestRecordAppendsHashChainedAudit` is `//go:build integration`. It uses PostgreSQL 16, `store.PrepareAppRole`, `CreateTenant`, and `CreateUser`, then `WriterEmitter` over `*store.DB`. One metered `Record` at the cap writes `spend.budget_created`, `spend.usage_recorded`, `spend.budget_warning`, and `spend.budget_hold` once each. `VerifyAudit` accepts the chain. The other tenant's chain does not contain the usage event. A repeated `Record` does not append a second usage row. `make integration` exited 0, including this test (`services/spend` 0.076s) and the control-plane store tests (`services/store` 0.126s, `services/api` 0.275s).

## Postgres persistence tests

`//go:build integration` in `services/spend/store_integration_test.go` and `services/api/spend_integration_test.go`, using the existing `store.PrepareAppRole`, `store.Open`, and `store.Truncate` testdb pattern:

- `TestPersistentLedgerSurvivesRestart`: creates a budget and usage on one `spend.NewWithStore` instance, constructs new instances against the same database, and checks warning/hold/override/rollover state, duplicate detection, rollups, budget listing, and hash-chain audit counts survive restart.
- `TestPersistentLedgerBudgetUpdateSurvivesRestart`: `UpdateBudget` persists the cap and warning percent, and cross-tenant lookup returns not found.
- `TestPersistentLedgerConcurrencyAcrossInstances`: two service instances ingest 30 unique events plus 30 copies of one duplicate concurrently; totals, warning-once, usage audit rows, and `VerifyAudit` hold under the tenant transaction lock.
- `TestMountedSpendLedgerPersistsAcrossRestart` in `services/api`: mounts `spend.Handler` on the control-plane server, writes a budget and usage, then a fresh server and service read the same budget and still hold at the cap.

All four persistence integration tests, plus the existing `services/store` and `services/api` integration suites, passed on a local PostgreSQL 18 test database (2026-12-28).

## End-to-end tests

None. Nothing here enrols an endpoint, runs a coding agent, or opens the console. `Decide` is not wired to a harness hook.

## Live tests

None. Component 10 is the planned place for real-accounting live tests. This run did not call a model provider, a billing API, or a cloud account. Prices in tests and in `pricing.example.json` are synthetic.

## User-perspective tests

A caller with the Go API can create a budget, ingest usage, and ask `Decide` before an action. The HTTP tests do that as a client: create, ingest, decide, duplicate, conflict, override, and read a rollup. There is no browser UI and no logged-in console user. The handler does not check the console roles in `contracts/rbac`.

## Performance

No performance claim. The ledger sums matching events under one mutex. The concurrent tests check totals, not latency. `go test -race -count=1` in `services/spend` took about 1.0s of test runtime on this machine, dominated by the race detector, not by a benchmark.

## Failures and negatives

These failed earlier in the same session. The final `make ci` is the run that counts.

- First `go test` in `contracts/spend` and `services/spend` failed to compile: `no non-test Go files`. The tests were written before the implementation.
- First `golangci-lint run` in `services/spend` reported 4 `errcheck` issues, all unchecked `Body.Close` (`handler.go` and `integration_test.go`). The final lint run reports 0 issues. `contracts/spend` was already 0 issues.
- `testrig` `TestLayout` failed once with missing `services/spend/BUILD-REPORT.md` and `TEST-REPORT.md`, because those files are now required by the layout test and had not been written yet.
- `go test ./...` at the repository root still fails with `directory prefix . does not contain modules listed in go.work or their selected dependencies`. CI calls `make test`.
- The race detector is local only. CI does not pass `-race`.
- No live provider test and no harness-hook test. The Postgres test uses the local throwaway role `governance` / `governance_app`, not a cloud account. Unmetered usage is covered only as "does not move the USD cap." Sub-micro truncation is asserted, not fixed.
- `GOWORK=off go test -tags integration` in `services/spend` fails with `missing go.sum entry` for `github.com/jackc/pgx/v5`. Inside this repo the parent `go.work` supplies the module graph, and that is how `make integration` and CI run. There is no `services/spend/go.sum`.
- A sink that calls back into `Service` from `Emit` is untested and will deadlock. The rollback test uses a sink that rejects `spend.budget_warning` without retaining the batch.

## Evidence

`make ci` on the rebased tree exited 0. `make integration` with `GOVERNANCE_TEST_DATABASE_URL` set to the local Postgres 16 database exited 0.

JSON pass/fail counts for the default (non-integration) tests: `contracts/spend` 17 pass / 0 fail; `services/spend` 34 pass / 0 fail.

```text
ok  	github.com/yansigit/agent-governance/services/spend	0.026s
ok  	github.com/yansigit/agent-governance/services/spend	0.076s
```

The first line is `make test`. The second is `make integration` for the same module, which also runs `TestRecordAppendsHashChainedAudit`.

Race:

```text
ok  	github.com/yansigit/agent-governance/contracts/spend	1.011s
ok  	github.com/yansigit/agent-governance/services/spend	1.042s
```

First compile failure:

```text
github.com/yansigit/agent-governance/contracts/spend: no non-test Go files in /agent/repos/agent-governance/contracts/spend
FAIL	github.com/yansigit/agent-governance/contracts/spend [build failed]
github.com/yansigit/agent-governance/services/spend: no non-test Go files in /agent/repos/agent-governance/services/spend
FAIL	github.com/yansigit/agent-governance/services/spend [build failed]
```

First lint failure (then fixed):

```text
services/spend/handler.go:131:20: Error return value of `r.Body.Close` is not checked (errcheck)
services/spend/integration_test.go:153:25: Error return value of `res.Body.Close` is not checked (errcheck)
services/spend/integration_test.go:211:22: Error return value of `res.Body.Close` is not checked (errcheck)
services/spend/integration_test.go:232:22: Error return value of `res.Body.Close` is not checked (errcheck)
4 issues:
* errcheck: 4
```

`make ci` after the rebase exited 0. golangci-lint reported `0 issues` in every module, including the new control-plane modules. `services/spend` unit tests were `ok` in 0.026s. `make integration` was `ok` for every module.

GitHub Actions run `47618735527` (pull request #2, head `2ab47ee43ce70bf756f8195aa6515c546c79fad5`) concluded `success`: `format` 7s, `lint` 1m43s, `unit-tests` 1m11s, `integration-tests` 1m35s, `ci-gate` 5s. https://github.com/yansigit/agent-governance/actions/runs/47618735527 `release` was not triggered. That run is the parent of the commit that records this URL. The earlier run `47580530757` is the pre-rebase head.
