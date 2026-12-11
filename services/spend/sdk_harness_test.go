package spend_test

import (
	"context"
	"testing"
	"time"

	contract "github.com/SYProds/agent-governance/contracts/spend"
	"github.com/SYProds/agent-governance/services/spend"
)

// WP3b: a server-side LangGraph agent reports model usage with the SDK
// harness id; it is priced like any other usage and can be budgeted.
func TestSDKHarnessUsageIsPricedAndBudgeted(t *testing.T) {
	svc, err := spend.New(testTable(t), spend.NopEmitter{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	if _, err := svc.CreateBudget(ctx, spend.NewBudget{
		TenantID: "local", Scope: spend.ScopeHarness, ScopeID: "langgraph",
		Period: "day", CapUSD: "0.001", WarnPercent: "50",
	}); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Ingest(ctx, contract.UsageEvent{
		EventID: "e1", TenantID: "local", UserID: "u1", EndpointID: "rag",
		HarnessID: "langgraph", Model: "example-fast", SessionID: "s1",
		InputTokens: 400, OutputTokens: 100, OccurredAt: at, Metering: contract.MeteringAPIKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !got.Priced || got.CostUSD != "0.000600" || got.HarnessID != "langgraph" {
		t.Fatalf("ingest = %#v", got)
	}
	d, err := svc.Decide(ctx, contract.DecisionQuery{TenantID: "local", HarnessID: "langgraph", At: at})
	if err != nil {
		t.Fatal(err)
	}
	if d.Action != contract.DecisionWarn {
		t.Fatalf("decision = %s, want warn at 60%% of cap", d.Action)
	}
}
