package spend

import (
	"context"
	"time"
)

// Audit actions emitted for a later audit-log worker. The payload is metadata:
// ids, token counts, and USD amounts. It does not carry prompts or file contents.
const (
	ActionUsageRecorded   = "spend.usage_recorded"
	ActionBudgetWarning   = "spend.budget_warning"
	ActionBudgetHold      = "spend.budget_hold"
	ActionPeriodReset     = "spend.period_reset"
	ActionOverrideGranted = "spend.override_granted"
	ActionBudgetCreated   = "spend.budget_created"
)

const auditActor = "spend-tracker"

// AuditEvent is one fact the audit log can append. Emitters should treat a
// returned error as "nothing in this batch was retained".
type AuditEvent struct {
	TenantID string
	At       time.Time
	Actor    string
	Action   string
	Target   string
	Payload  map[string]string
}

// AuditEmitter receives audit-style events. The spend service does not write
// the hash-chained log itself. Emit must not call back into Service; the
// service holds its lock across the call.
type AuditEmitter interface {
	Emit(ctx context.Context, events []AuditEvent) error
}

// NopEmitter drops events. Tests and callers that have not wired an audit
// worker pass this explicitly.
type NopEmitter struct{}

// Emit implements AuditEmitter.
func (NopEmitter) Emit(context.Context, []AuditEvent) error { return nil }
