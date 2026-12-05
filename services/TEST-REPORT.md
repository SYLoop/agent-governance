# TEST-REPORT

Package: services (control plane) and the new contracts modules
Component: WP0.5 component 2 — control plane core
Date: 2026-12-05
Commit: implementation `6d81d1702e243ec61d95bfb834a2f0bd4e73f206` on `wp05-control-plane-core`. The CI links below were added in a later docs commit.

## Scope

Unit tests for policy evaluation, the hash chain, export, metrics, and the tenant header. Integration tests against PostgreSQL 16 for row level security, append-only triggers, tamper detection, evaluation, push/ack, and the HTTP API. No console, no endpoint binary, no cloud account.

## Commands

Repository root. `go version go1.27.4 linux/amd64`. golangci-lint `2.15.0`. Local database: PostgreSQL 16.15, role `governance` (superuser, migrate only) and `governance_app` (NOSUPERUSER NOBYPASSRLS).

```sh
make fmt-check
make lint
make test
GOVERNANCE_TEST_DATABASE_URL=postgres://governance:governance@127.0.0.1:5432/governance?sslmode=disable make integration
```

`make test` is `go test ./...` inside each `go.work` module, without the `integration` tag. `make integration` passes `-tags integration -count=1`. `make lint` passes `--build-tags integration`, so the Postgres tests are typechecked.

The first `go test` of `services/policy` and `services/audit` failed to compile: `Evaluate`, `Document`, `AppendChain`, and `Verify` were undefined. That was the test written before the implementation. The implementation run passed. A later lint run failed on unchecked `Close` errors (7 in `services/store`, 1 in `services/api`) and was re-run after those closes were checked.

## Unit tests

Control-plane modules after the Close fix: `make test` counted 64 tests passed, 0 failed. `make fmt-check` exited 0. `make lint` reported `0 issues` in each module.

After rebasing onto main (endpoint inventory included), `make test` across every `go.work` module counted 102 tests passed, 0 failed. `go test -tags integration` across those modules counted 108 passed, 0 failed. The 38 tests beyond the control-plane totals are the inventory packages that landed on main. The six Postgres tests are unchanged.

| Module | What the tests assert |
|---|---|
| `services/policy` | First matching rule wins. `terraform-destroy` denies. A hold on `/workspace/**` does not apply outside that tree. Empty default denies. `claude-*` allows that model prefix and not `gpt-5`. Effect `permit` and path glob `[` are invalid. Budget JSON is not evaluated. |
| `services/audit` | An intact chain verifies. Empty verifies. Changing a payload fails. Rewriting one hash without the next link fails. Swapping `prev_hash` fails. Two tenants with the same payload do not share a hash. JSONL and CSV exports carry a SHA-256 proof and round-trip through `Verify`. |
| `services/policy/metrics` | Three pushes raise the pending gauge to 3. Two acks lower it to 1 and record two histogram samples. The scrape text contains the three metric names. A zero push does not move the gauge. |
| `services/gateway` | Push counts new receipts. A push error does not raise pending. A repeat ack does not observe the histogram twice. |
| `services/api` | Missing `X-Tenant-ID` is 401. A header that does not match the path is 403. These two do not touch Postgres. |
| `services/store` | Canonical JSON sorts keys. A second JSON value is rejected. |
| `contracts/registry`, `contracts/audit`, `contracts/spend` | The inventory, audit-writer, and spend interfaces accept the values a later component will send. Unmetered spend keeps an empty amount. |
| `contracts/harness`, `contracts/rbac`, `endpoint/agent`, `testrig` | Unchanged scaffold behavior. `testrig` now also requires the new modules in `go.work` and the `integration-tests` CI job. |

## Integration tests

`make integration` against local PostgreSQL: 70 tests passed, 0 failed. Six of those exist only with `-tags integration`:

| Test | Result |
|---|---|
| `store.TestMigrateRejectsSuperuserRole` | pass — `Migrate` rejects the superuser role `governance` |
| `store.TestCrossTenantReadsDenied` | pass — tenant B cannot get or list tenant A's endpoint or users; `SELECT count(*)` with no predicate returns 1 for A and 0 for B while the superuser sees 1; RLS is enabled and forced; an insert of B's tenant id inside A's transaction is rejected |
| `store.TestHarnessAliasEvaluationAndEffectivePolicy` | pass — `cursor` is stored as `grok`; `gemini-cli` is rejected; role `owner` is rejected; v1 still denies after v2 exists; budget rules round-trip; an endpoint assignment beats a tenant assignment; first ack is recorded, the repeat is not; pending goes from 1 to 0 |
| `store.TestTamperFailsVerificationAndExportStaysInsideTenant` | pass — tenant B's JSONL export does not contain tenant A's hostname; CSV for A includes the proof line; superuser `UPDATE` and `DELETE` on `audit_log` fail while the trigger is enabled; `UPDATE` of `policy_versions` fails; after the trigger is disabled and one payload is rewritten, `VerifyAudit` for A returns `audit.ErrTampered` and B still verifies; the application role's `UPDATE` fails |
| `api.TestHTTPCrossTenantDenied` | pass — fetching A's endpoint with B's header and path is 404; a mismatched header is 403 |
| `api.TestHTTPEvaluateExportAndPropagation` | pass — evaluate returns deny on version 1; push and ack of the default fleet move the Prometheus histogram; JSONL export has a proof line and `X-Audit-Chain-Head`; verify returns `{"ok":true}` |

`TestHTTPEvaluateExportAndPropagation` is the propagation measurement. Numbers are in Performance.

## End-to-end tests

The HTTP tests above walk create-tenant, enrol, evaluate, push, ack, export, and verify through `httptest`. There is no browser and no installed endpoint agent.

## Live tests

No test talked to a cloud account, registry, or device. PostgreSQL for the local integration run was on this machine. GitHub Actions executed `.github/workflows/ci.yml` on pull request #4. Run `47581632991` (event `pull_request`, head `6d81d1702e243ec61d95bfb834a2f0bd4e73f206`) concluded `success`: `format` https://github.com/yansigit/agent-governance/actions/runs/47581632991/job/145867167320, `lint` https://github.com/yansigit/agent-governance/actions/runs/47581632991/job/145867167139, `unit-tests` https://github.com/yansigit/agent-governance/actions/runs/47581632991/job/145867167377, `integration-tests` https://github.com/yansigit/agent-governance/actions/runs/47581632991/job/145867167347, `ci-gate` https://github.com/yansigit/agent-governance/actions/runs/47581632991/job/145867570244. Run page: https://github.com/yansigit/agent-governance/actions/runs/47581632991. The `integration-tests` job used a `postgres:16` service container. The `release` workflow was not triggered. GitGuardian Security Checks on the same commit succeeded and reported no secrets: https://github.com/yansigit/agent-governance/runs/145867163962. This is CI for the implementation commit, not a live endpoint fleet.

## User-perspective tests

A caller of the HTTP API, played by `httptest`:

- Creates a tenant without a tenant header and receives an id.
- With `X-Tenant-ID` set to that id, enrols endpoints, stores a policy, and gets `deny` for `terraform-destroy`.
- Pushes the tenant assignment and acks every receipt. A second tenant's id in the header cannot read the first tenant's endpoint (404). A header for one tenant and a path for another is 403.
- Exports JSONL and reads `X-Audit-Chain-Head`. Verify returns ok until the chain is tampered in the database test, which then fails verification.

No console click-through. The UI is a later component.

## Performance

Measured on this VM (linux amd64, Go 1.27.4, PostgreSQL 16.15 on localhost, `httptest`, acks issued serially). One push transaction writes every receipt. Each ack is its own HTTP request and includes the audit append. The clock is `acked_at - pushed_at` for that receipt. Because acks are serial and share one push timestamp, p50 sits near the middle of the ack loop. This is not a network hop to an endpoint agent.

Default, which is what CI runs (`n=200`):

```text
policy_push_propagation n=200 push_wall_ms=13.445 ack_wall_ms=105.287 prop_min_ms=13.650 prop_p50_ms=68.278 prop_p99_ms=117.654 prop_max_ms=118.439 pending_after_push=200 pending_after_ack=0 histogram_count=200
```

`PROPAGATION_N=1000` on the same machine, same command:

```text
policy_push_propagation n=1000 push_wall_ms=53.646 ack_wall_ms=484.136 prop_min_ms=54.386 prop_p50_ms=299.764 prop_p99_ms=533.669 prop_max_ms=538.049 pending_after_push=1000 pending_after_ack=0 histogram_count=1000
```

Push of 1000 receipts was 53.646 ms in one transaction. Recording 1000 serial acks was 484.136 ms of wall time. The histogram sample count was 1000. Pending ended at 0.

## Failures and negatives

- The first policy and audit tests failed to compile because the functions did not exist yet. They pass now.
- Lint failed once on unchecked `Close` errors, then passed with `0 issues`.
- `make test` does not run the six Postgres tests. Forgetting `make integration` would miss tamper detection and cross-tenant denial. CI runs both, and `ci-gate` requires both.
- The propagation numbers are not endpoint RTTs. A real fleet would add the agent connection. The gauge is process-local, so two API processes would each count their own pending receipts.
- No race-detector run is in CI. It was not run for the Postgres tests in this report.
- No test covers a crashed process between push and ack, a partitioned audit table, or a webhook delivery.
- Tenant B's export test allows an empty proof tenant id only when that chain has no entries. In the run, B had a `tenant.create` event, and the export did not contain A's hostname.

## Evidence

`make integration` (local), exit 0. The Postgres package lines:

```text
ok  github.com/yansigit/agent-governance/services/api    1.044s
ok  github.com/yansigit/agent-governance/services/store  0.098s
```

Control-plane unit tests: 64 passed, 0 failed. Control-plane tests with `-tags integration`: 70 passed, 0 failed, of which 6 are the Postgres tests listed above. After the rebase onto main, the whole workspace is 102 unit tests passed and 108 integration-tag tests passed, 0 failed. `make lint`: `0 issues` in every module, including `contracts/inventory` and `endpoint/agent`.

GitHub Actions run `47581632991` on pull request #4 (`pull_request`, head `6d81d1702e243ec61d95bfb834a2f0bd4e73f206`) concluded `success` for `format`, `lint`, `unit-tests`, `integration-tests`, and `ci-gate`. https://github.com/yansigit/agent-governance/actions/runs/47581632991. GitGuardian succeeded with no secrets found. `release` was not in the run. That Actions run is CI for the implementation commit. The commit that records this URL is a docs follow-up and does not, by itself, re-prove the Go tests.
