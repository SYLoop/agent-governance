package spend

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	auditcontract "github.com/yansigit/agent-governance/contracts/audit"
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
	ActionBudgetUpdated   = "spend.budget_updated"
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

// WriterEmitter appends each audit event through contracts/audit.Writer.
// *store.DB implements that writer. Each Append is its own call: if a later
// event in the batch fails, earlier events may already be on the chain while
// the ledger change is rolled back.
type WriterEmitter struct {
	Writer auditcontract.Writer
}

// Emit implements AuditEmitter.
func (e WriterEmitter) Emit(ctx context.Context, events []AuditEvent) error {
	if e.Writer == nil {
		return errNilAudit
	}
	for _, ev := range events {
		payload := ev.Payload
		if payload == nil {
			payload = map[string]string{}
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		actor := strings.TrimSpace(ev.Actor)
		if actor == "" {
			actor = auditActor
		}
		target := strings.TrimSpace(ev.Target)
		if target == "" {
			target = ev.TenantID
		}
		if err := e.Writer.Append(ctx, ev.TenantID, actor, ev.Action, target, raw, ev.At); err != nil {
			return err
		}
	}
	return nil
}
