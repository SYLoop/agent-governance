# TEST-REPORT

Package: `services/spend` and `contracts/spend`
Component: WP0.5 component 6 — spend tracking and budget caps
Date: 2026-12-05
Commit: branch `wp05-spend-tracking`

## Scope

Unit and integration tests for pricing, period windows, idempotent usage ingest, budget thresholds, period reset, tenant isolation, and the HTTP decision API. Live accounting against a model provider is out of scope for this component.

## Commands

Repository root. `go version go1.27.4 linux/amd64`. golangci-lint `2.15.0`.

```sh
make ci
(cd contracts/spend && go test -race -count=1 ./...)
(cd services/spend && go test -race -count=1 ./...)
```

`make ci` is `make fmt-check`, then `make lint`, then `make test`.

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
| `contracts/spend` | 16 | 0 | Valid API-key and unmetered events; rejected empty ids, zero time, bad metering, negative tokens; stable decision and reason tokens; decision query requires tenant and time |
| `services/spend` | 32 | 0 | Example pricing file has no secret-shaped strings; exact micro-dollar quote; sub-micro truncation; rejected price tables; UTC day/week/month windows including the month and Monday boundaries |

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

`gofmt -l` on the new Go files was empty after formatting. golangci-lint v2.15.0 reported `0 issues` in `contracts/spend` and `services/spend` on the final run.

`go test -race -count=1 ./...` exited 0 in both modules.

## Integration tests

`TestHTTPSpendFlow` and `TestHTTPConcurrentTenants` run the JSON handler on `httptest.Server`. They are in `services/spend` and are part of the 32 passing test events above (2 of the top-level tests).

The flow posts a user budget, checks 79.9% allow and 80% warn, repeats an event id, rejects a conflicting payload with HTTP 409, reaches a hold at 100%, grants an override, checks a second tenant with the same event id, lists budgets and rollups for one tenant, and checks that February spend is zero. The concurrent test posts 20 events for each of two tenants and expects $0.000060 in each.

No test starts PostgreSQL, NATS, or another service process. The HTTP tests do not call the network.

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
- No live provider test, no database, no authentication test, and no harness-hook test. Unmetered usage is covered only as "does not move the USD cap." Sub-micro truncation is asserted, not fixed.
- A sink that calls back into `Service` from `Emit` is untested and will deadlock. The rollback test uses a sink that rejects `spend.budget_warning` without retaining the batch.

## Evidence

Final local test lines (cache not required; `-count=1`):

```text
ok  	github.com/yansigit/agent-governance/contracts/spend	0.005s
ok  	github.com/yansigit/agent-governance/services/spend	0.045s
```

JSON pass/fail counts from that same tree, before `make ci` was re-run with these report files present: `contracts/spend` 16 pass / 0 fail; `services/spend` 32 pass / 0 fail.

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

`make ci` on this tree exited 0. `gofmt` printed nothing. Every module reported `0 issues` and `ok`:

```text
ok  	github.com/yansigit/agent-governance/contracts/harness	0.001s
ok  	github.com/yansigit/agent-governance/contracts/rbac	0.001s
ok  	github.com/yansigit/agent-governance/contracts/spend	0.001s
ok  	github.com/yansigit/agent-governance/endpoint/agent	0.001s
ok  	github.com/yansigit/agent-governance/services/api	0.001s
ok  	github.com/yansigit/agent-governance/services/audit	0.001s
ok  	github.com/yansigit/agent-governance/services/gateway	0.001s
ok  	github.com/yansigit/agent-governance/services/policy	0.002s
ok  	github.com/yansigit/agent-governance/services/spend	0.031s
ok  	github.com/yansigit/agent-governance/testrig	0.002s
```

GitHub Actions run `47580530757` (pull request #2, head `df78adc6aeec7cb733477d975514d49d3e1409a0`) concluded `success`: `format` 7s, `lint` 55s, `unit-tests` 38s, `ci-gate` 3s. https://github.com/yansigit/agent-governance/actions/runs/47580530757 `release` was not triggered. That run is the parent of the commit that records this URL.
