package enforce

import (
	"context"
	"strings"
	"testing"

	"github.com/yansigit/agent-governance/observability"
	"github.com/yansigit/agent-governance/services/policy"
)

func TestEnforceEmitsSpanAndCounterWithoutCommandText(t *testing.T) {
	mem := observability.InstallMemory("enforcement")
	t.Cleanup(func() { _ = mem.Shutdown(context.Background()) })
	secret := "sk-" + strings.Repeat("e", 24)
	command := "git status " + secret
	eng, _ := engineWith(t, staticPolicy{snap(policy.EffectAllow, "")}, nil, nil)
	out, err := eng.Enforce(context.Background(), Proposal{
		Family: "claude-code", Tool: "Bash", Command: command, SessionID: "s",
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Final != "allow" {
		t.Fatalf("final %s", out.Final)
	}
	text := ""
	for _, sp := range mem.Spans.Ended() {
		text += sp.Name() + "\n"
		for _, a := range sp.Attributes() {
			text += string(a.Key) + "=" + a.Value.String() + "\n"
		}
		for _, ev := range sp.Events() {
			text += ev.Name + "\n"
		}
	}
	if !strings.Contains(text, "enforcement.decide") || !strings.Contains(text, "enforcement.result=allow") {
		t.Fatalf("span missing:\n%s", text)
	}
	if strings.Contains(text, secret) || strings.Contains(text, "git status") {
		t.Fatalf("command leaked:\n%s", text)
	}
	rm, err := mem.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name == "governance.enforcement.decisions" {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("enforcement counter missing")
	}
	logs := strings.Join(append(mem.Bodies(), mem.LogAttrs()...), "\n")
	if strings.Contains(logs, secret) || strings.Contains(logs, "git status") {
		t.Fatalf("log leaked:\n%s", logs)
	}
}
