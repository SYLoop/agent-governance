# TEST-REPORT

Package: `ops/datastore`
Component: WP6 6f datastore scale and the Postgres performance lab
Date: 2026-12-08
Commit: based on `ef88755afb742b6a341af8ee9ce7506d0cd9781d`. The commit that adds this file is the pull request head.

## Scope

Checks that the lab's pure helpers, the committed evidence, and a live PostgreSQL 16 migration behave as the acceptance criteria require.

## Commands and results

Working directory: `/agent/repos/agent-governance`. Go `go1.27.4 linux/amd64`.

```sh
go test -count=1 -timeout 120s ./ops/datastore/
```

Result: pass, after `evidence/` was written by the lab command in `BUILD-REPORT.md`. `TestCommittedEvidence` reads those files. It requires audit and spend RPS above 0, concurrency above 0, migration errors equal to 0, a request count above 0 in expand, backfill, and contract, EXPLAIN text containing `Execution Time`, a sequential scan before the index, an index scan after it, Redis measured, and PgBouncer measured.

```sh
go test -tags integration -count=1 -timeout 180s -run TestMigrationAndExplainAgainstPostgres ./ops/datastore/
```

Result: pass in 1.61 s on the first green run, against PostgreSQL 16.16 at `127.0.0.1:5432`. The test creates `labit_<pid>`, seeds 20000 rows, runs EXPLAIN ANALYZE before and after the concurrent index, then runs the migration at concurrency 4 with a 250 ms hold. The assertion is `errors == 0` and each phase served at least one request. That run is not the source of the RPS figures. Those come only from `cmd/lab`.

The lab command itself exited 0:

```text
audit_rps=54754.09 concurrency=16 migration_errors=0 explain_before_ms=7.281 explain_after_ms=0.254
```

## Acceptance

| Criterion | Result |
|---|---|
| Load test reports real RPS and concurrency | Audit ingest 54754.09 RPS at concurrency 16. Spend ingest 55821.45 RPS at concurrency 16. PgBouncer 31675.25 RPS at 16 clients. Redis 188715.08 RPS at concurrency 16. Counts, durations, and error counts are in `evidence/summary.json`. |
| Migration shows continuous traffic and 0 failed requests | expand 37352 requests, backfill 21573 requests, contract 32573 requests. Errors 0 in each phase and in the total. Retries 0. |
| Before and after EXPLAIN ANALYZE are committed | `evidence/explain-before.txt` warm execution 7.281 ms, Parallel Seq Scan, 556 rows. `evidence/explain-after.txt` warm execution 0.254 ms, Bitmap Index Scan, 556 rows. |

## Not run

- A load test longer than 10 seconds. Not run. The 10 second run is the measurement the acceptance criterion asks for.
- RDS, Aurora, or ElastiCache. Not run. This VM has no AWS credentials. The datastore package stops at the local Postgres 16 and Redis, the same way WP1b stops at the AWS login.

## Repo checks on this machine

`make fmt-check` exited 0. `make test` exited 0 (every module, including `ops/datastore`). `make lint` exited 0. `golangci-lint` 2.15.0 reported 0 issues in every module, with `--build-tags integration`.
