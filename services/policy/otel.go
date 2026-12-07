package policy

import (
	"context"
	"time"

	"github.com/yansigit/agent-governance/contracts/inventory"
	"github.com/yansigit/agent-governance/observability"
	"go.opentelemetry.io/otel/attribute"
)

// EvaluateContext evaluates doc and records a latency span.
// The action's path, command text, and model id are not span attributes.
func EvaluateContext(ctx context.Context, doc Document, action Action) (Decision, error) {
	start := time.Now()
	ctx, span := observability.Start(ctx, "policy.evaluate",
		attribute.String("governance.component", "policy"),
	)
	defer span.End()
	d, err := Evaluate(doc, action)
	effect := string(d.Effect)
	if err != nil {
		effect = "error"
		span.RecordError(err)
	}
	observability.RecordPolicyLatency(ctx, time.Since(start), effect)
	span.SetAttributes(
		attribute.String("policy.effect", effect),
		attribute.Int("policy.rule_index", d.RuleIndex),
	)
	observability.Info(ctx, "policy decision", "effect", effect, "rule_index", d.RuleIndex)
	return d, err
}

// EvaluateMCPContext evaluates MCP servers and records latency.
// Server names, commands, and URLs are not span attributes.
func EvaluateMCPContext(ctx context.Context, doc Document, servers []inventory.MCPServer, findings []inventory.Finding) (MCPEvaluation, error) {
	start := time.Now()
	ctx, span := observability.Start(ctx, "policy.evaluate.mcp",
		attribute.String("governance.component", "policy"),
	)
	defer span.End()
	ev, err := EvaluateMCP(doc, servers, findings)
	decision := "allow"
	blocked := 0
	for _, d := range ev.Decisions {
		if d.Effect == DecisionBlocked {
			blocked++
		}
	}
	switch {
	case err != nil:
		decision = "error"
		span.RecordError(err)
	case blocked > 0:
		decision = "deny"
	case !ev.Configured:
		decision = "hold"
	}
	observability.RecordPolicyLatency(ctx, time.Since(start), decision)
	span.SetAttributes(
		attribute.Int("policy.mcp_count", len(ev.Decisions)),
		attribute.Int("policy.mcp_blocked", blocked),
	)
	observability.Info(ctx, "mcp policy decision", "decision", decision, "blocked", blocked)
	return ev, err
}

// EvaluateModelsContext evaluates model usage and records latency.
// Model ids are not span attributes.
func EvaluateModelsContext(ctx context.Context, doc Document, usages []ModelUsage) (ModelEvaluation, error) {
	start := time.Now()
	ctx, span := observability.Start(ctx, "policy.evaluate.models",
		attribute.String("governance.component", "policy"),
	)
	defer span.End()
	ev, err := EvaluateModels(doc, usages)
	decision := "allow"
	denied := 0
	for _, d := range ev.Decisions {
		if d.Effect == string(EffectDeny) {
			denied++
		}
	}
	switch {
	case err != nil:
		decision = "error"
		span.RecordError(err)
	case denied > 0:
		decision = "deny"
	case !ev.Configured:
		decision = "hold"
	}
	observability.RecordPolicyLatency(ctx, time.Since(start), decision)
	span.SetAttributes(attribute.Int("policy.model_denied", denied))
	observability.Info(ctx, "model policy decision", "decision", decision, "denied", denied)
	return ev, err
}
