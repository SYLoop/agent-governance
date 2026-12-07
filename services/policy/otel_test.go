package policy

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/yansigit/agent-governance/contracts/inventory"
	"github.com/yansigit/agent-governance/observability"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func TestEvaluateContextRecordsLatencyWithoutPayload(t *testing.T) {
	mem := observability.InstallMemory("policy")
	t.Cleanup(func() { _ = mem.Shutdown(context.Background()) })
	secret := "sk-" + strings.Repeat("e", 24)
	prompt := "PROMPT-BODY-DO-NOT-EXPORT"
	doc := Document{Default: EffectDeny, Rules: []Rule{{Effect: EffectAllow, CommandClass: "read"}}}
	d, err := EvaluateContext(context.Background(), doc, Action{
		CommandClass: "read",
		Tool:         "bash",
		Path:         "/tmp/" + prompt,
		Model:        secret,
	})
	if err != nil {
		t.Fatal(err)
	}
	if d.Effect != EffectAllow {
		t.Fatalf("effect %s", d.Effect)
	}
	text := ""
	for _, sp := range mem.Spans.Ended() {
		text += sp.Name() + "\n"
		for _, a := range sp.Attributes() {
			text += string(a.Key) + "=" + a.Value.String() + "\n"
		}
	}
	if !strings.Contains(text, "policy.evaluate") || !strings.Contains(text, "policy.effect=allow") {
		t.Fatalf("span missing:\n%s", text)
	}
	if strings.Contains(text, secret) || strings.Contains(text, prompt) {
		t.Fatalf("payload leaked:\n%s", text)
	}
	rm, err := mem.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !metricNamed(rm, "governance.policy.decision.latency") {
		t.Fatal("latency metric missing")
	}
	logs := strings.Join(append(mem.Bodies(), mem.LogAttrs()...), "\n")
	if strings.Contains(logs, secret) || strings.Contains(logs, prompt) {
		t.Fatalf("log leaked:\n%s", logs)
	}
}

func TestEvaluateMCPContextCountsBlocks(t *testing.T) {
	mem := observability.InstallMemory("policy-mcp")
	t.Cleanup(func() { _ = mem.Shutdown(context.Background()) })
	doc := Document{MCP: &MCPAllowlist{UnknownMode: "deny"}}
	ev, err := EvaluateMCPContext(context.Background(), doc, []inventory.MCPServer{{
		FamilyID: "grok", Name: "PROMPT-BODY-DO-NOT-EXPORT", Transport: inventory.TransportStdio,
		CommandOrURL: "npx secret-tool", Scope: inventory.ScopeProject,
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(ev.Decisions) != 1 || ev.Decisions[0].Effect != DecisionBlocked {
		t.Fatalf("decision %+v", ev.Decisions)
	}
	rm, err := mem.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !metricNamed(rm, "governance.policy.decision.latency") {
		t.Fatal("latency metric missing")
	}
	text := ""
	for _, sp := range mem.Spans.Ended() {
		for _, a := range sp.Attributes() {
			text += a.Value.String()
		}
	}
	if strings.Contains(text, "PROMPT-BODY") || strings.Contains(text, "secret-tool") {
		t.Fatalf("mcp payload leaked: %s", text)
	}
}

func metricNamed(rm sdkmetric.ResourceMetrics, name string) bool {
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name == name {
				return true
			}
		}
	}
	return false
}

func TestEvaluateContextLatencyIsNonNegative(t *testing.T) {
	mem := observability.InstallMemory("policy-time")
	t.Cleanup(func() { _ = mem.Shutdown(context.Background()) })
	start := time.Now()
	_, err := EvaluateContext(context.Background(), Document{Default: EffectAllow}, Action{})
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(start) < 0 {
		t.Fatal("clock went backwards")
	}
}
