# BUILD-REPORT

Package: `ops/datastore`
Component: WP6 6f datastore scale, including the Postgres performance lab (6f.1)
Date: 2026-12-08
Commit: based on `ef88755afb742b6a341af8ee9ce7506d0cd9781d`. The commit that adds this file is the pull request head.

## What was built

A datastore scale package that runs on PostgreSQL 16 and Redis 7. It is the control-plane ingestion shape for spend events, time-partitioned audit ingestion, and endpoint events, plus the performance lab Derek asked to fold into this package.

The lab does four things:

- EXPLAIN ANALYZE of one tenant, one model, and one day, before and after `spend_events_tenant_model_time` on `(tenant_id, model, occurred_at)`. The index is built with `CREATE INDEX CONCURRENTLY`.
- The same predicate on `spend_events_part`, partitioned by month, after the matching index.
- A load test of single-row inserts into partitioned `audit_ingest` and into `spend_events`, then the same audit insert through PgBouncer in transaction pooling mode.
- An expand/contract migration on `endpoint_events`: add `payload_json`, backfill, validate a check constraint, drop `NOT NULL` on `payload`, then drop `payload`, while insert-and-read traffic keeps running. A request that fails after retries increments the error count. This run's error count is 0.
- Redis `XADD` on `governance:endpoint-events` for the endpoint event path.

`store.Migrate` is unchanged. Applying `ops/datastore/sql/001_v1.sql` plus the index statements is a separate step so the expand/contract demo can still start from the pre-expand table.

## Commands

Working directory: `/agent/repos/agent-governance`. Go `go1.27.4 linux/amd64`. PostgreSQL `16.16` (Ubuntu 16.16-0ubuntu0.24.04.1), started with `pg_ctlcluster 16 main`. Redis server v7.0.15. PgBouncer 1.22.0. The machine reported 4 CPUs. Docker was not installed; Postgres, Redis, and PgBouncer are apt services and a local PgBouncer process.

`GOVERNANCE_LAB_ADMIN_URL` was a superuser URL for `127.0.0.1:5432`. It was not passed as an argument and it is not printed here.

```sh
gofmt -w ops/datastore/*.go ops/datastore/cmd/lab/main.go
go test -count=1 -timeout 120s ./ops/datastore/
GOVERNANCE_TEST_DATABASE_URL set in the environment
go test -tags integration -count=1 -timeout 180s ./ops/datastore/
go run ./ops/datastore/cmd/lab -out ops/datastore/evidence -seed-rows 200000 -concurrency 16 -duration 10s -migrate-concurrency 8 -hold 500ms
```

## Test results

Unit tests and the integration migration test passed after the lab wrote `ops/datastore/evidence/`. The integration test's own error count was 0. The numbers below are from `evidence/summary.json`, not from that shorter test.

| Measurement | Result |
|---|---|
| Postgres | PostgreSQL 16.16 |
| Seed rows | 200000 |
| Rows matching the explain predicate | 556 |
| EXPLAIN before, warm run | 7.281 ms, Parallel Seq Scan |
| EXPLAIN after, warm run | 0.254 ms, Bitmap Index Scan on `spend_events_tenant_model_time` |
| EXPLAIN partitioned, warm run | 0.258 ms, Bitmap Index Scan on `spend_events_part_2026_12` only, 556 rows |
| Audit insert load | concurrency 16, 547547 requests, 0 errors, 10.000111672 s, 54754.09 RPS, p50 0.224 ms, p99 1.338 ms |
| Spend insert load | concurrency 16, 558221 requests, 0 errors, 10.000115826 s, 55821.45 RPS, p50 0.218 ms, p99 1.348 ms |
| PgBouncer audit insert | ran, transaction pooling, server pool 8, client concurrency 16, 316784 requests, 0 errors, 10.000994886 s, 31675.25 RPS, p50 0.421 ms, p99 1.430 ms |
| Redis XADD | ran, concurrency 16, 1887181 commands, 0 errors, 10.000159796 s, 188715.08 RPS, p50 0.078 ms, p99 0.177 ms |
| Migration | concurrency 8, 91498 requests, 0 errors, 0 retries |
| Migration expand | 37352 requests, 0 errors, ADD COLUMN 2.024 ms |
| Migration backfill | 21573 requests, 0 errors, 37352 rows updated, 259.773 ms, VALIDATE 2.380 ms |
| Migration contract | 32573 requests, 0 errors, phase window 502.381 ms including the 500 ms hold between `DROP NOT NULL` and `DROP COLUMN` |

RPS figures are successful requests divided by the measured wall time, printed to two decimal places. The unrounded ratios are the `rps` fields in `evidence/summary.json`.

## Evidence

- `ops/datastore/evidence/explain-before.txt`
- `ops/datastore/evidence/explain-after.txt`
- `ops/datastore/evidence/explain-partition.txt`
- `ops/datastore/evidence/summary.json`
- `ops/datastore/evidence/load-test.json`
- `ops/datastore/evidence/load-test-spend.json`
- `ops/datastore/evidence/load-test-pgbouncer.json`
- `ops/datastore/evidence/migration.json`
- `ops/datastore/evidence/redis.json`

## Honest negatives

- `services/store.Migrate` does not create these tables. Existing integration tests keep the current schema.
- `deploy/compose.yaml` does not gain a PgBouncer service. `testrig/install_test.go` locks the compose service list. The lab starts PgBouncer itself.
- The 10 second load, the 200000-row explain, and the Redis run are not CI jobs. CI runs `go test` (which checks the committed evidence files) and `make integration` (which repeats a short migration and explain on whatever Postgres the job provides).
- This is one 4-CPU VM running Ubuntu's PostgreSQL 16.16, not RDS, not ElastiCache, and not a multi-node pool. The scaling note says what that ceiling implies.
- Docker was not used. PgBouncer's first attempt failed because PgBouncer 1.22 rejects `daemon = 0` in the ini file. The recorded run uses an ini without that key.

## Out of scope

Pipeline standards, progressive delivery, DORA, ephemeral environments, CloudFormation, and the runbook game-day are separate pull requests.
