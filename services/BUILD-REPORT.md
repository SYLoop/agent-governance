# BUILD-REPORT

Package: services (control plane: api, gateway, policy, audit, store) and contracts (registry, policy, audit, spend)
Component: WP0.5 component 2 — control plane core
Date: 2026-12-05
Commit: implementation `6d81d1702e243ec61d95bfb834a2f0bd4e73f206` on `wp05-control-plane-core`. The CI links below were added in a later docs commit.

## What was built

A PostgreSQL-backed control plane for tenants, users, enrolled endpoints, and harness instances; a versioned policy engine with dry-run evaluation; policy push to endpoints with Prometheus propagation metrics; and an append-only hash-chained audit log with verification and JSONL/CSV export.

Later components can import:

- `contracts/registry.InventorySink` — endpoint inventory reports harness installs. This package stores them. It does not discover binaries.
- `contracts/audit.Writer` — spend tracking and inventory append audit events. `*store.DB` implements it.
- `contracts/spend.Recorder` and `Reader` — interfaces only. No ledger, price table, or cap enforcement.
- `contracts/policy.Controller` — push and ack. `services/gateway` updates the Prometheus registry when those calls succeed.
- `services/policy.Evaluate` — the matcher enforcement will call. Budget rules are stored and ignored here.

Row level security is forced on every tenant table. The application role must be `NOSUPERUSER` and `NOBYPASSRLS`. `Migrate` refuses a superuser role. Queries run inside a transaction that sets `app.tenant_id`. A query with no tenant predicate still returns only that tenant's rows.

Policy versions and the audit log reject `UPDATE` and `DELETE` with a trigger. The application role also has no update or delete grant on those tables. Verification recomputes SHA-256 over a length-prefixed encoding of the previous hash, id, tenant, sequence, timestamp, actor, action, target, and the exact payload bytes. A rewritten payload fails verification even if a superuser disabled the trigger to write it.

HTTP is `services/api`. `X-Tenant-ID` must match the tenant in the path. `POST /v1/tenants` is the bootstrap and does not take that header. `services/api/cmd/controlplane` listens on `GOVERNANCE_HTTP_ADDR` (default `127.0.0.1:8080`).

## Commands

Working directory: repository root. Toolchain: `go1.27.4 linux/amd64`, golangci-lint `v2.15.0`, PostgreSQL 16.15 (local) for integration.

```sh
make fmt-check
make lint
make test
GOVERNANCE_TEST_DATABASE_URL=postgres://governance:governance@127.0.0.1:5432/governance?sslmode=disable make integration
```

Propagation figures below:

```sh
cd services/api
GOVERNANCE_TEST_DATABASE_URL=postgres://governance:governance@127.0.0.1:5432/governance?sslmode=disable \
  go test -tags integration -count=1 -run TestHTTPEvaluateExportAndPropagation -v .
PROPAGATION_N=1000 GOVERNANCE_TEST_DATABASE_URL=postgres://governance:governance@127.0.0.1:5432/governance?sslmode=disable \
  go test -tags integration -count=1 -run TestHTTPEvaluateExportAndPropagation -v .
```

`make test` does not pass `-tags integration`, so it does not need Postgres. `make integration` does, and it exits 1 when `GOVERNANCE_TEST_DATABASE_URL` is unset. CI's `integration-tests` job runs that target against a `postgres:16` service. The database user in that job is `governance` / `governance`, and the test creates `governance_app` / `governance_app`. Both passwords exist only for that ephemeral database.

## Test results

`make fmt-check` printed nothing and exited 0. `make lint` reported `0 issues` in every module, including the inventory modules that landed on main. Control-plane `make test`: 64 passed, 0 failed. Control-plane `make integration`: 70 passed, 0 failed (the same unit tests plus 6 Postgres tests). After the rebase, the whole workspace is 102 unit tests passed and 108 integration-tag tests passed, 0 failed.

Detail, failures, and the propagation numbers: `services/TEST-REPORT.md`. Design rows: `services/COMPLETION-REPORT.md`.

## Evidence

- Schema and forced RLS: `services/store/schema.sql`
- Hash and tamper detection: `services/audit/chain.go`, `services/audit/chain_test.go`, `services/store/integration_test.go` `TestTamperFailsVerificationAndExportStaysInsideTenant`
- Cross-tenant denial: `TestCrossTenantReadsDenied`, `services/api/integration_test.go` `TestHTTPCrossTenantDenied`
- Propagation log lines are in `services/TEST-REPORT.md`
- GitHub Actions run `47581632991` on pull request #4, event `pull_request`, head `6d81d1702e243ec61d95bfb834a2f0bd4e73f206`: conclusion `success`. https://github.com/yansigit/agent-governance/actions/runs/47581632991
  - `format` success, https://github.com/yansigit/agent-governance/actions/runs/47581632991/job/145867167320
  - `lint` success, https://github.com/yansigit/agent-governance/actions/runs/47581632991/job/145867167139
  - `unit-tests` success, https://github.com/yansigit/agent-governance/actions/runs/47581632991/job/145867167377
  - `integration-tests` success, https://github.com/yansigit/agent-governance/actions/runs/47581632991/job/145867167347
  - `ci-gate` success, https://github.com/yansigit/agent-governance/actions/runs/47581632991/job/145867570244
- GitGuardian Security Checks on the same commit succeeded and reported no secrets: https://github.com/yansigit/agent-governance/runs/145867163962
- The `release` workflow was not triggered. This run is CI for the implementation commit. The docs commit that records these URLs does not, by itself, re-prove the Go tests.

## Honest negatives

- No endpoint process is connected. Propagation time is the control plane recording a push and then serial HTTP acks against local Postgres, not a laptop agent's round trip. The pending gauge is process-local.
- Audit search filters are actor, action, target, and time. Session, command class, and decision are not columns. Tool-call proposal/decision/result is not a dedicated record. `Append` will store a JSON payload when a later component sends one.
- Export is JSONL and CSV with per-row hashes and a proof line. There is no SIEM webhook.
- Tenants are selected by the `X-Tenant-ID` header. There is no IdP, enrolment token, or mTLS.
- Retention days are stored and not enforced. Teams are a string on the endpoint, not a table. Audit rows are not range-partitioned by day.
- Spend tracking, endpoint discovery, the console, approvals, the kill switch, and the persistent endpoint channel are not implemented.
- `go test ./...` at the repository root still fails because of `go.work`. Use `make test`.
- The race detector is not in CI.

## Out of scope

Endpoint inventory (`endpoint/` and `contracts/inventory`) landed on main during this branch. This branch does not edit those files and does not ingest that report. Spend tracking beyond `contracts/spend`, the console, Helm, Terragrunt, and the enrolment channel are also untouched.
