# Scaling note

Package: `ops/datastore`. Measured 2026-12-08 on this VM (4 CPUs) against PostgreSQL 16.16 and Redis 7.0.15. These are not production-fleet numbers.

## What was measured

Single-row inserts, default `synchronous_commit`, one Postgres server, no replica.

| Path | Concurrency | RPS | p50 | p99 | Errors |
|---|---|---|---|---|---|
| `audit_ingest`, partitioned by month, indexed `(tenant_id, ts)`, direct connections | 16 | 54754.09 | 0.224 ms | 1.338 ms | 0 |
| `spend_events`, indexed `(tenant_id, model, occurred_at)`, direct connections | 16 | 55821.45 | 0.218 ms | 1.348 ms | 0 |
| `audit_ingest` through PgBouncer 1.22, transaction pooling, `default_pool_size` 8, simple protocol | 16 clients | 31675.25 | 0.421 ms | 1.430 ms | 0 |
| Redis `XADD` `governance:endpoint-events` | 16 | 188715.08 | 0.078 ms | 0.177 ms | 0 |

The tuning query returns 556 rows out of 200000 for one tenant, one model, and one day.

| Plan | Warm execution | Node |
|---|---|---|
| Before the secondary index | 7.281 ms | Parallel Seq Scan |
| After `CREATE INDEX CONCURRENTLY` on `(tenant_id, model, occurred_at)` | 0.254 ms | Bitmap Index Scan |
| Same predicate on the December partition only | 0.258 ms | Bitmap Index Scan on `spend_events_part_2026_12` |

The partitioned plan names only `spend_events_part_2026_12`. It does not scan the other monthly partitions. That is the pruning result in `evidence/explain-partition.txt`.

## Ceiling

On this VM the single-row Postgres insert path holds about 55k RPS at concurrency 16, with p99 around 1.3 ms. PgBouncer, given 16 clients and 8 server connections, holds about 32k RPS and adds latency (p50 0.421 ms against 0.224 ms direct). It did not raise the ceiling. It did keep the error count at 0 while cutting server connections in half. Redis, for the endpoint event path, holds about 189k XADD/s at the same concurrency, with p99 0.177 ms.

The migration held concurrency 8 for 91498 insert-and-read requests with 0 errors while the table changed shape. That is a correctness result under load, not a throughput ceiling.

## Next bottleneck

The Postgres insert path is one round trip per row and waits for commit. At 16 connections the p99 is already an order of magnitude above the median, which is the usual sign of commit and lock queueing on one server. PgBouncer's lower RPS shows the pool, not the client count, is the limit once server connections drop to 8. The index seek is no longer the expensive part of the read: 0.254 ms against 7.281 ms for the same 556 rows.

## Path past it

1. Batch ingestion. `COPY` or multi-row inserts for audit and spend, instead of one INSERT per request. The seed already uses `COPY` for the 200000-row load; the measured RPS does not.
2. Keep the hot endpoint stream in Redis and drain it to the partitioned `audit_ingest` table. Redis measured 188715 RPS here; Postgres measured 54754.
3. Raise PgBouncer's `default_pool_size` only after the batch size goes up. A larger pool of single-row commits will queue on WAL flush, which this run already shows.
4. Add months with `PartitionDDL` as the clock moves. The parent index is what the December plan used. New partitions need that index created with the partition, which `CREATE INDEX` on the parent does in PostgreSQL 16.
5. Production RDS and ElastiCache are not in this measurement. They wait on the same AWS login gate as WP1b.

`services/store.Migrate` does not apply this schema yet. Doing that in the same change would make the pre-expand migration demo unrepeatable on a database that had already been contracted, and it would force every existing truncate list to learn the new tables. The SQL in this package is the schema to apply when an environment is ready for the durable ingestion path.
