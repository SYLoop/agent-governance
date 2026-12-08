# Datastore scale

WP6 package 6f, including the Postgres performance lab (6f.1).

The lab recreates a database on PostgreSQL 16, loads spend and audit rows, records EXPLAIN ANALYZE before and after an index, runs a zero-downtime expand/contract migration under continuous traffic, and measures Redis XADD throughput.

```sh
export GOVERNANCE_LAB_ADMIN_URL=postgres://USER:PASSWORD@127.0.0.1:5432/postgres?sslmode=disable
make datastore-lab
```

The URL stays in the environment. The command does not take the password as an argument. Measured output is written to `ops/datastore/evidence/`. The run leaves the `governance_scale` database in place.

`make integration` runs a shorter migration and explain check when `GOVERNANCE_TEST_DATABASE_URL` is set. It does not repeat the 10 second load test.
