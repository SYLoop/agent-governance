// Package spend accounts for coding-agent token usage and enforces budget caps.
//
// Operators supply a pricing table. API-key usage is converted to USD with
// integer micro-dollars. Subscription-seat usage is stored as tokens and
// labeled unmetered; it does not consume a USD cap. At the warning line
// (default 80%) the service emits a warning event. At 100% it places a hold.
// Enforcement, built separately, calls Decide before a new agent action.
//
// Audit records leave through AuditEmitter. This package does not hash the
// chain itself. NewWithStore persists the ledger and appends audit events in
// one PostgreSQL transaction per mutation; New keeps the in-memory fallback
// for tests and dev. Live provider accounting is a later component.
package spend
