# BUILD-REPORT

Package: `services/spend` and `contracts/spend`
Component: WP0.5 component 6 — spend tracking and budget caps
Date: 2026-12-05
Commit: branch `wp05-spend-tracking` (hash recorded in the pull request)

## What was built

An in-memory spend ledger and a small shared contract.

`contracts/spend` is the vocabulary enforcement can call later: a usage event (tenant, team, user, endpoint, harness, model, session, repo, token counts, metering) and a decision (`allow`, `warn`, `hold`) with the reason tokens `no_budget`, `under_warn`, `warn_threshold`, `cap_reached`, and `override`.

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
- Audit-style events go out through `AuditEmitter`. This package does not write the hash-chained audit log. `Emit` is one batch; on error the ledger change is rolled back.
- `Handler` exposes `POST /v1/usage`, `POST /v1/budgets`, `GET /v1/budgets`, `GET /v1/budgets/{id}`, `POST /v1/decisions`, `GET /v1/rollups`, and `POST /v1/overrides`.

No code was added under `services/api`, `services/audit`, `services/policy`, `services/gateway`, or `endpoint/agent`.

## Commands

Working directory: repository root unless noted. Toolchain: `go1.27.4 linux/amd64` (`GOTOOLCHAIN=go1.27.4`; the workspace asks for `go 1.27`, and `go1.27.0` was not the toolchain the local `go` command could download). golangci-lint `v2.15.0` at `/tmp/golangci-lint`.

```sh
gofmt -w contracts/spend/*.go services/spend/*.go
make fmt-check
make lint
make test
make ci
(cd contracts/spend && go test -race -count=1 ./...)
(cd services/spend && go test -race -count=1 ./...)
```

`make test` and `make lint` loop every module in `go.work`, including the two new ones.

## Test results

Final `make ci` exited 0. Details, including the compile failure before the implementation existed and the errcheck findings, are in `services/spend/TEST-REPORT.md`.

`go test -json -count=1` on the final tree:

- `contracts/spend`: 16 pass, 0 fail
- `services/spend`: 32 pass, 0 fail (this count includes subtests)
- `go test -race -count=1` in each of those two modules exited 0

## Evidence

- `contracts/spend/usage.go`, `contracts/spend/decision.go`
- `services/spend/service.go`, `services/spend/pricing.go`, `services/spend/handler.go`, `services/spend/pricing.example.json`
- `services/spend/service_test.go`, `services/spend/integration_test.go`, `services/spend/pricing_test.go`, `services/spend/period_test.go`
- `go.work` lists `./contracts/spend` and `./services/spend`
- Local `make ci` exit 0. `services/spend` `ok` in 0.031s. golangci-lint `0 issues` in every module, including `contracts/spend` and `services/spend`.
- GitHub Actions run `47580530757` on pull request #2, event `pull_request`, head `df78adc6aeec7cb733477d975514d49d3e1409a0`: conclusion `success`. Jobs `format` (7s), `lint` (55s), `unit-tests` (38s), and `ci-gate` (3s) all succeeded. https://github.com/yansigit/agent-governance/actions/runs/47580530757
- `release` did not run on the pull request. This docs note is a follow-up commit; the run above is the parent that executed the Go tests.

## Honest negatives

- The ledger is a process-local map. There is no PostgreSQL `spend_ledger`, no restart survival, and summation scans every event. That is not the fleet-scale store in the product design.
- Live provider accounting is not in this component. No invoice, no Anthropic or OpenAI account, and no real price was fetched. Component 10 is where those live tests belong. The example table is illustrative.
- USD math truncates toward zero below one micro-dollar. One cache token at $0.10 per million tokens costs 0 micros. The unit test locks that in.
- Unmetered usage cannot trip a USD cap. A seat plan with a token blow-up stays `allow` until some other priced budget applies. The product design asks for that labeling; it is also a hole if someone expected a token cap.
- The HTTP handler does not authenticate or authorize. It is an internal adapter for later wiring behind the admin API, not a public port.
- `AuditEmitter` is not the hash-chained audit log. A sink that returns an error is treated as having retained nothing; a sink that persists part of the batch and then returns an error would disagree with the rollback.
- `Emit` runs while the service lock is held. A sink that calls back into the service deadlocks.
- `CreateBudget`'s audit timestamp uses `time.Now`. Accounting periods use the caller-supplied timestamp, not that clock.
- The race detector passed locally and is not in CI.
- `go test ./...` at the repository root still fails, as the scaffold report already says. Use `make test`.
- Enforcement (blocking a harness action), the approvals queue, the console spend view, and endpoint telemetry ingestion are not built here. `Decide` and `GrantOverride` are the hooks those pieces call.

## Out of scope

Control-plane registry, policy engine, hash-chained audit log, endpoint inventory, console UI, Helm, Terragrunt, and live cloud accounting. Those stay on their own branches and modules.
