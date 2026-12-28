// Package store is the PostgreSQL persistence for the control plane.
// Every tenant-scoped query runs inside a transaction that sets app.tenant_id.
// Row level security is forced on the tables, so a query without a predicate
// still cannot read another tenant. The audit log and policy versions are
// append-only: triggers reject UPDATE and DELETE. Harness sessions, kill
// switches, redacted session events, and the spend ledger live in the same
// database.
package store
