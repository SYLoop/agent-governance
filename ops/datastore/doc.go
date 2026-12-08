// Package datastore is the WP6 control-plane scale package.
//
// It benchmarks audit and spend ingestion on PostgreSQL 16, records
// EXPLAIN ANALYZE before and after an index, runs a zero-downtime
// expand/contract migration under continuous traffic, and measures Redis
// throughput for the endpoint event path. The Postgres performance lab
// (design 6f.1) is this package, not a separate module.
package datastore
