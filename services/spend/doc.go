// Package spend accounts for coding-agent token usage and enforces budget caps.
//
// Operators supply a pricing table. API-key usage is converted to USD with
// integer micro-dollars. Subscription-seat usage is stored as tokens and
// labeled unmetered; it does not consume a USD cap. At the warning line
// (default 80%) the service emits a warning event. At 100% it places a hold.
// Enforcement, built separately, calls Decide before a new agent action.
//
// Audit records leave through AuditEmitter. This package does not write the
// hash-chained audit log. The ledger is in memory. Live provider accounting
// is a later component.
package spend
