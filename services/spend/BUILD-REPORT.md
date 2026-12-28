# BUILD-REPORT

Package: `services/spend` and `contracts/spend`
Component: WP0.5 component 6 — spend tracking and budget caps
Date: 2026-12-06
Commit: branch `wp05-spend-tracking`, rebased onto main after PRs #3 and #4. Head hash is in the pull request.

## What was built

A spend ledger with PostgreSQL persistence and an in-memory fallback, plus a small shared contract.

`contracts/spend` keeps the control-plane interfaces from main (`Event`, `Recorder`, `Reader`, `Status`, states `ok` / `warn` / `hold`) and the decision vocabulary (`allow`, `warn`, `hold`, reasons `no_budget`, `under_warn`, `warn_threshold`, `cap_reached`, `override`). `services/spend.Service` implements `Recorder` and `Reader`.

`services/spend` does the accounting:

- API-key usage is priced from an operator-supplied JSON table. Amounts are integer micro-dollars. The table is data, not a secret. `pricing.example.json` uses made-up models (`example-fast`, `example-large`), not a vendor price list and not an API key.
- Subscription-seat usage (`metering: unmetered`) stores tokens and a cost of zero, labeled unmetered. It does not consume a USD cap.
- API-key usage for a model missing from the table is rejected (`ErrUnpriced`) and is not stored as $0.
- Harness ids go through `contracts/harness`. `cursor` is stored as `grok`.
- Budgets have a scope (`tenant`, `team`, `user`, `endpoint`, `harness`, `model`, `repo`, `session`), a UTC period (`day`, `week` starting Monday, `month`), a positive USD cap, and a warning percent that defaults to 80 and must be greater than 0 and less than 100.
- Crossing the warning line emits `spend.budget_warning` once per budget per period. Crossing the cap emits `spend.budget_hold` once and `Decide` returns `hold` until an override is granted for that period. 79.9% allows, 80% warns, 99.9% still warns, 100% and above hold.
- Usage event ids are idempotent per tenant. The same payload is a duplicate. A different payload is `ErrConflict`.
- A new period zeros the cap for decisions. The old period's ledger stays. A reset event is emitted once when the high-water period moves forward.
- `Decide` is the decision API. The most restrictive matching budget wins. An override lifts only that budget's hold for the current period.
- Rollups group priced and unmetered tokens by user, team, endpoint, harness, model, repo, or session.
- Audit-style events go out through `AuditEmitter`. `WriterEmitter` implements that by calling `contracts/audit.Writer.Append` once per event. `*store.DB` is that writer, so a recorded usage event is appended to the tenant's hash chain. This package still does not hash the chain itself.
- `Record` accepts the control-plane `Event`. The same payload is stored once. A priced `AmountUSD` is used as given. A metered event with an empty amount is priced from the table. An unmetered event must leave the amount empty. A harness family (`cursor` → `grok`) is canonicalized; any other harness instance id is stored as given. `Status` reads the cap for the UTC period that contains the current time.
- `Handler` exposes `POST /v1/usage`, `POST /v1/budgets`, `GET /v1/budgets`, `GET /v1/budgets/{id}`, `PATCH /v1/budgets/{id}`, `POST /v1/decisions`, `GET /v1/rollups`, `POST /v1/overrides`, and `GET /healthz`. `PATCH` changes the cap and the warning percent of a budget the caller already created. Scope, period, and scope id stay as they were. The next `Decide` uses the new cap. `GET /healthz` is the process check for the `spend` command in `cmd/spend`.
- `NewWithStore` persists budgets, usage events (`spend_ledger`), period warning/hold marks, high-water marks, holds, and overrides in PostgreSQL via `services/store`. Every mutation reloads the tenant state under a tenant advisory lock and commits the ledger diff and the hash-chained audit events in one transaction. `New` keeps the in-memory ledger for tests and dev. `services/api/cmd/controlplane` uses `NewWithStore` with its database; `cmd/spend` keeps the in-memory fallback.

The original component added no code under `services/api`, `services/audit`, `services/policy`, `services/gateway`, or `endpoint/agent`. The PostgreSQL persistence follow-up wires `services/api/cmd/controlplane` to `NewWithStore` and adds the API persistence integration test.

## Commands

Working directory: repository root unless noted. Toolchain: `go1.27.4 linux/amd64` (`GOTOOLCHAIN=go1.27.4`; the workspace asks for `go 1.27`, and `go1.27.0` was not the toolchain the local `go` command could download). golangci-lint `v2.15.0` at `/tmp/golangci-lint`.

```sh
make ci
GOVERNANCE_TEST_DATABASE_URL=postgres://governance:governance@127.0.0.1:5432/governance?sslmode=disable make integration
```

`make ci` is fmt, lint (`golangci-lint run --build-tags integration`), and `make test`. `make integration` is `go test -tags integration -count=1` in every module. The database URL is the local throwaway role, same shape as CI, not a production secret.

`make test` and `make lint` loop every module in `go.work`, including the two new ones.

## Test results

After the rebase onto main (endpoint inventory and control-plane core), `make ci` exited 0 and `make integration` exited 0. Details are in `services/spend/TEST-REPORT.md`.

`go test -json -count=1` on the final tree:

- `contracts/spend`: 16 pass, 0 fail
- `services/spend`: 32 pass, 0 fail (this count includes subtests)
- `go test -race -count=1` in each of those two modules exited 0

## Evidence

- `contracts/spend/usage.go`, `contracts/spend/decision.go`
- `services/spend/service.go`, `services/spend/persistence.go`, `services/spend/pricing.go`, `services/spend/handler.go`, `services/spend/pricing.example.json`
- `services/store/schema.sql` (`spend_budgets`, `spend_ledger`, `spend_periods`, `spend_high_water`, `spend_holds`, `spend_overrides`), `services/store/spend_store.go`
- `services/spend/service_test.go`, `services/spend/integration_test.go`, `services/spend/store_integration_test.go`, `services/spend/pricing_test.go`, `services/spend/period_test.go`, `services/api/spend_integration_test.go`
- `go.work` lists `./contracts/spend`, `./services/spend`, and the control-plane modules from main (`./services/store`, `./contracts/audit`, `./contracts/registry`, and the rest).
- Local `make ci` exit 0 after the rebase. `services/spend` unit tests `ok` in 0.026s. golangci-lint `0 issues` in every module.
- Local `make integration` exit 0. `services/spend` `ok` in 0.076s, including `TestRecordAppendsHashChainedAudit`.
- GitHub Actions run `47618735527` on pull request #2, head `2ab47ee43ce70bf756f8195aa6515c546c79fad5`: conclusion `success`. Jobs `format` (7s), `lint` (1m43s), `unit-tests` (1m11s), `integration-tests` (1m35s), and `ci-gate` (5s) all succeeded. https://github.com/yansigit/agent-governance/actions/runs/47618735527
- The pre-rebase run `47580530757` (head `df78adc6aeec7cb733477d975514d49d3e1409a0`) does not cover this head. This note is a follow-up commit; the run above is the parent that executed the tests.

## Honest negatives

- The PostgreSQL path is a tenant snapshot cache: each operation loads that tenant's rows into memory, computes the change, and writes the diff under a tenant lock. Summation and rollups still scan the tenant's events in Go; they are not SQL aggregates, and loading all tenant events per call is not the fleet-scale store in the product design. `New` remains in memory for tests and for the standalone `cmd/spend` process. In persistent mode, `GetBudget` with an empty `tenant_id` can only see tenants already loaded in this process because row level security requires a tenant context.
- Live provider accounting is not in this component. No invoice, no Anthropic or OpenAI account, and no real price was fetched. Component 10 is where those live tests belong. The example table is illustrative.
- USD math truncates toward zero below one micro-dollar. One cache token at $0.10 per million tokens costs 0 micros. The unit test locks that in.
- Unmetered usage cannot trip a USD cap. A seat plan with a token blow-up stays `allow` until some other priced budget applies. The product design asks for that labeling; it is also a hole if someone expected a token cap.
- The HTTP handler does not authenticate or authorize. It is an internal adapter for later wiring behind the admin API, not a public port.
- `AuditEmitter` is not the hash-chained audit log. A sink that returns an error is treated as having retained nothing; a sink that persists part of the batch and then returns an error would disagree with the rollback.
- `WriterEmitter` still calls `Append` once per event for the in-memory service, and each `*store.DB.Append` commits on its own; that legacy path is not atomic. `NewWithStore` commits the ledger diff and all audit events for the mutation in one PostgreSQL transaction, with rollback of the in-process maps if the commit fails.
- `Emit` runs while the service lock is held. A sink that calls back into the service deadlocks.
- `Status` uses `time.Now`, not the event clock. `Record` requires `at_unix_nano`.
- The registry is not queried on ingest. In the persistent path a tenant id that is not a row in `tenants` fails because the spend tables and `audit_log` have foreign keys to `tenants`.
- `CreateBudget`'s audit timestamp uses `time.Now`. Accounting periods use the caller-supplied timestamp, not that clock.
- `go test -race -count=1` in `services/spend` passes on the final tree, and the persistence integration tests also pass under `-race` against a local PostgreSQL 18 test database. CI does not pass `-race`.
- `go test ./...` at the repository root still fails, as the scaffold report already says. Use `make test`.
- Enforcement (blocking a harness action), the approvals queue, and endpoint telemetry ingestion are not built here. `Decide` and `GrantOverride` are the hooks those pieces call. The console calls this HTTP API for rollups and caps. On the installed control plane that handler is mounted in the API process and persists in PostgreSQL, which is the ledger the console and the journeys share. `cmd/spend` serves the same handler when the ledger runs as its own process and still uses the in-memory fallback.

## Out of scope

The registry, policy engine, hash-chain implementation, and endpoint inventory stay in the modules that landed on main. This package calls the audit writer and does not replace those modules. Console UI, Helm, Terragrunt, and live provider accounting are still later work.
