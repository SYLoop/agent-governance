package enforce

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	auditc "github.com/SYProds/agent-governance/contracts/audit"
	"github.com/SYProds/agent-governance/contracts/harness"
	"github.com/SYProds/agent-governance/observability"
	"github.com/SYProds/agent-governance/services/policy"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// Proposal is one tool call a harness is about to run.
type Proposal struct {
	Family    string
	Event     string
	SessionID string
	CWD       string
	Tool      string
	Command   string
	Paths     []string
	Model     string
	ToolUseID string
	UserID    string
	Endpoint  string
	TeamID    string
	Repo      string
}

// Outcome is the gate's answer. Final is allow or deny, which is what the
// harness is told. The tool command is not run by this package.
type Outcome struct {
	Final     string
	Reason    string
	DecidedBy string
	Class     string
	Path      string
	RuleIndex int
	PolicyID  string
	Version   int
	HoldID    string
	Approver  string
	Note      string
	BudgetAct string
	BudgetWhy string
	Effect    policy.Effect
	Result    string
	Harness   string
	Tool      string
	SessionID string
	Command   string
	ToolUseID string
	CheckName string
}

// Check is an extra pre-policy gate, such as the MCP allowlist or the model
// rules. It returns an empty effect to defer to the tool-call policy, or
// deny/hold with a reason the agent sees. An error denies the call.
type Check interface {
	Name() string
	Check(ctx context.Context, p Proposal) (policy.Effect, string, error)
}

// KillSwitch reports whether a kill covers this tool call.
// Active is true for a tenant or endpoint block, and for a session kill of sessionID.
type KillSwitch interface {
	Active(sessionID string) (bool, error)
}

// Engine evaluates policy before a tool call and writes the audit record.
// A configured KillSwitch is checked before policy. A read error denies the call.
type Engine struct {
	Policy   PolicySource
	Budget   BudgetDecider
	Holds    HoldStore
	Kill     KillSwitch
	Checks   []Check
	Audit    auditc.Writer
	TenantID string
	Actor    string
	Timeout  time.Duration
	Now      func() time.Time
}

// Enforce classifies p, evaluates the current policy version, applies a
// budget decision when one is configured, and pauses on hold.
// A failure of policy, budget, or audit denies the call.
func (e *Engine) Enforce(ctx context.Context, p Proposal) (Outcome, error) {
	ctx, span := observability.Start(ctx, "enforcement.decide",
		attribute.String("governance.component", "enforcement"),
	)
	defer span.End()
	p.Family = canonicalFamily(p.Family)
	out := Outcome{
		Final:     "deny",
		Result:    "blocked",
		DecidedBy: "fail-closed",
		Harness:   p.Family,
		Tool:      p.Tool,
		SessionID: p.SessionID,
		Command:   Redact(p.Command),
		ToolUseID: p.ToolUseID,
		RuleIndex: -1,
	}
	if e.Actor == "" {
		e.Actor = "endpoint-hook"
	}
	if e.Audit == nil || e.TenantID == "" {
		out.Reason = "audit log is not configured"
		observability.RecordEnforcement(ctx, "deny")
		return out, errors.New(out.Reason)
	}
	if e.Kill != nil {
		active, err := e.Kill.Active(p.SessionID)
		if err != nil {
			out.Reason = "kill switch could not be read"
			return e.finish(ctx, "enforcement.decision", out)
		}
		if active {
			out.DecidedBy = "kill"
			out.Reason = "kill switch"
			out.Final = "deny"
			out.Result = "blocked"
			return e.finish(ctx, "enforcement.decision", out)
		}
	}
	if e.Policy == nil {
		out.Reason = "policy is not configured"
		return e.finish(ctx, "enforcement.decision", out)
	}
	snap, err := e.Policy.Load()
	if err != nil {
		out.Reason = "policy could not be loaded"
		return e.finish(ctx, "enforcement.decision", out)
	}
	out.PolicyID = snap.PolicyID
	out.Version = snap.Version

	class, matchPath := ClassifyIn(p.CWD, p.Tool, p.Command, p.Paths)
	out.Class = class
	out.Path = matchPath

	for _, c := range e.Checks {
		effect, reason, err := c.Check(ctx, p)
		if err != nil {
			out.DecidedBy = "fail-closed"
			out.CheckName = c.Name()
			out.Reason = c.Name() + " check failed"
			return e.finish(ctx, "enforcement.decision", out)
		}
		switch effect {
		case "":
			continue
		case policy.EffectDeny:
			out.DecidedBy, out.CheckName, out.Effect = "check", c.Name(), effect
			out.Final, out.Result, out.Reason = "deny", "blocked", reason
			return e.finish(ctx, "enforcement.decision", out)
		case policy.EffectHold:
			out.DecidedBy, out.CheckName, out.Effect = "check", c.Name(), effect
			out.Reason = reason
			return e.hold(ctx, out)
		case policy.EffectAllow:
			continue
		default:
			out.DecidedBy, out.CheckName = "fail-closed", c.Name()
			out.Reason = c.Name() + " returned an unknown effect"
			return e.finish(ctx, "enforcement.decision", out)
		}
	}
	decision, err := policy.EvaluateContext(ctx, snap.Document, policy.Action{
		CommandClass: class,
		Tool:         p.Tool,
		Model:        p.Model,
		Path:         matchPath,
		Harness:      p.Family,
	})
	if err != nil {
		out.Reason = "policy evaluation failed"
		return e.finish(ctx, "enforcement.decision", out)
	}
	out.Effect = decision.Effect
	out.RuleIndex = decision.RuleIndex
	out.DecidedBy = "policy"

	if e.Budget != nil {
		verdict, err := e.Budget.Decide(ctx, BudgetQuery{
			TenantID:   e.TenantID,
			TeamID:     p.TeamID,
			UserID:     p.UserID,
			EndpointID: p.Endpoint,
			HarnessID:  p.Family,
			Model:      p.Model,
			Repo:       p.Repo,
			SessionID:  p.SessionID,
			At:         e.now(),
		})
		if err != nil {
			out.DecidedBy = "fail-closed"
			out.Reason = "budget decision failed"
			out.Final = "deny"
			out.Result = "blocked"
			return e.finish(ctx, "enforcement.decision", out)
		}
		switch verdict.Action {
		case BudgetAllow, BudgetWarn:
			out.BudgetAct = verdict.Action
			out.BudgetWhy = verdict.Reason
		case BudgetHold:
			out.BudgetAct = verdict.Action
			out.BudgetWhy = verdict.Reason
			if out.Effect == policy.EffectAllow {
				out.Effect = policy.EffectHold
				out.DecidedBy = "budget"
			}
		default:
			out.DecidedBy = "fail-closed"
			out.Reason = "budget decision was not allow, warn, or hold"
			out.Final = "deny"
			out.Result = "blocked"
			return e.finish(ctx, "enforcement.decision", out)
		}
	}

	switch out.Effect {
	case policy.EffectDeny:
		out.Final = "deny"
		out.Result = "blocked"
		out.Reason = denyReason(out)
		return e.finish(ctx, "enforcement.decision", out)
	case policy.EffectAllow:
		out.Final = "allow"
		out.Result = "allowed"
		out.Reason = allowReason(out)
		return e.finish(ctx, "enforcement.decision", out)
	case policy.EffectHold:
		return e.hold(ctx, out)
	default:
		out.DecidedBy = "fail-closed"
		out.Reason = "policy effect is not allow, deny, or hold"
		out.Final = "deny"
		out.Result = "blocked"
		return e.finish(ctx, "enforcement.decision", out)
	}
}

func (e *Engine) hold(ctx context.Context, out Outcome) (Outcome, error) {
	if e.Holds == nil {
		out.Final = "deny"
		out.Result = "blocked"
		out.DecidedBy = "fail-closed"
		out.Reason = "approval hold has no store configured"
		return e.finish(ctx, "enforcement.decision", out)
	}
	id, err := newID()
	if err != nil {
		out.Final = "deny"
		out.Result = "blocked"
		out.DecidedBy = "fail-closed"
		out.Reason = "approval hold id could not be created"
		return e.finish(ctx, "enforcement.decision", out)
	}
	out.HoldID = id
	out.Final = "deny"
	out.Result = "pending"
	why := out.Reason
	if why == "" {
		why = "policy hold"
		if out.Class != "" {
			why = "policy hold on " + out.Class
		}
	}
	out.Reason = "waiting for approval: " + why
	if _, err := e.finish(ctx, "enforcement.hold", out); err != nil {
		out.Result = "blocked"
		out.DecidedBy = "fail-closed"
		out.Reason = "approval hold could not be audited"
		return out, err
	}
	err = e.Holds.Begin(Hold{
		ID:        id,
		Class:     out.Class,
		Tool:      out.Tool,
		Command:   out.Command,
		SessionID: out.SessionID,
		Harness:   out.Harness,
		Reason:    why,
		Requested: e.now(),
	})
	if err != nil {
		out.Result = "blocked"
		out.DecidedBy = "fail-closed"
		out.Reason = "approval hold could not be opened"
		return e.finish(ctx, "enforcement.decision", out)
	}
	approval, err := e.Holds.Wait(id, e.timeout())
	if errors.Is(err, ErrHoldTimeout) {
		out.Final = "deny"
		out.Result = "blocked"
		out.DecidedBy = "timeout"
		out.Reason = "approval hold timed out (" + why + "); denied by default"
		return e.finish(ctx, "enforcement.decision", out)
	}
	if err != nil {
		out.Final = "deny"
		out.Result = "blocked"
		out.DecidedBy = "fail-closed"
		out.Reason = "approval hold failed"
		return e.finish(ctx, "enforcement.decision", out)
	}
	out.Approver = approval.Approver
	out.Note = approval.Note
	out.DecidedBy = "approver"
	if approval.Decision == "approve" {
		out.Final = "allow"
		out.Result = "allowed"
		out.Reason = "approver " + approval.Approver + " approved"
	} else {
		out.Final = "deny"
		out.Result = "blocked"
		out.Reason = "approver " + approval.Approver + " denied"
	}
	return e.finish(ctx, "enforcement.decision", out)
}

func enforcementResult(out Outcome) string {
	if out.Result == "pending" || out.Final == "hold" {
		return "hold"
	}
	if out.Final == "allow" {
		return "allow"
	}
	return "deny"
}

func (e *Engine) finish(ctx context.Context, action string, out Outcome) (Outcome, error) {
	defer func() {
		result := enforcementResult(out)
		trace.SpanFromContext(ctx).SetAttributes(attribute.String("enforcement.result", result))
		observability.RecordEnforcement(ctx, result)
		observability.Info(ctx, "enforcement decision", "result", result)
	}()
	payload, err := json.Marshal(auditBody(out))
	if err != nil {
		out.Final = "deny"
		out.Result = "blocked"
		out.DecidedBy = "fail-closed"
		return out, err
	}
	target := out.SessionID
	if out.ToolUseID != "" {
		target = out.ToolUseID
	}
	if target == "" {
		target = "tool-call"
	}
	if out.HoldID != "" {
		target = out.HoldID
	}
	if err := e.Audit.Append(ctx, e.TenantID, e.Actor, action, target, payload, e.now()); err != nil {
		out.Final = "deny"
		out.Result = "blocked"
		out.DecidedBy = "fail-closed"
		out.Reason = "audit log write failed"
		return out, err
	}
	return out, nil
}

func auditBody(out Outcome) map[string]any {
	decision := out.Final
	if out.Result == "pending" {
		decision = "hold"
	}
	body := map[string]any{
		"proposal": map[string]any{
			"harness":          out.Harness,
			"tool":             out.Tool,
			"command_class":    out.Class,
			"command_redacted": out.Command,
			"path":             out.Path,
			"session_id":       out.SessionID,
		},
		"policy": map[string]any{
			"id":         out.PolicyID,
			"version":    out.Version,
			"effect":     string(out.Effect),
			"rule_index": out.RuleIndex,
		},
		"decision":   decision,
		"decided_by": out.DecidedBy,
		"result":     out.Result,
		"reason":     out.Reason,
	}
	if out.HoldID != "" {
		body["hold_id"] = out.HoldID
	}
	if out.ToolUseID != "" {
		body["tool_use_id"] = out.ToolUseID
	}
	if out.CheckName != "" {
		body["check"] = out.CheckName
	}
	if out.Approver != "" {
		body["approver"] = out.Approver
	}
	if out.Note != "" {
		body["note"] = out.Note
	}
	if out.BudgetAct != "" {
		body["budget"] = map[string]any{"action": out.BudgetAct, "reason": out.BudgetWhy}
	}
	return body
}

func denyReason(out Outcome) string {
	if out.Class == "" {
		return "denied by policy " + out.PolicyID + " version " + strconv.Itoa(out.Version)
	}
	return "denied " + out.Class + " by policy " + out.PolicyID + " version " + strconv.Itoa(out.Version)
}

func allowReason(out Outcome) string {
	if out.BudgetAct == BudgetWarn {
		return "allowed with budget warning"
	}
	if out.Class == "" {
		return "allowed by policy " + out.PolicyID + " version " + strconv.Itoa(out.Version)
	}
	return "allowed " + out.Class + " by policy " + out.PolicyID + " version " + strconv.Itoa(out.Version)
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now().UTC()
	}
	return time.Now().UTC()
}

func (e *Engine) timeout() time.Duration {
	if e.Timeout > 0 {
		return e.Timeout
	}
	return 2 * time.Minute
}

func canonicalFamily(name string) string {
	if fam, ok := harness.Lookup(name); ok {
		return fam.ID
	}
	return name
}

func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
