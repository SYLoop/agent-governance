package enforce

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/yansigit/agent-governance/services/policy"
)

// Integration: the gate uses the real policy evaluator and the real
// hash-chain sealer, then a budget decision and an approval file.
func TestIntegration_PolicyAuditBudgetAndHold(t *testing.T) {
	dir := t.TempDir()
	chain := &ChainFile{Path: dir + "/audit.jsonl"}
	holds := FileHolds{Dir: dir + "/holds"}
	doc := policy.Document{
		Default: policy.EffectAllow,
		Rules: []policy.Rule{
			{Effect: policy.EffectDeny, CommandClass: ClassDestructiveShell},
			{Effect: policy.EffectHold, CommandClass: ClassNetworkEgress},
		},
	}
	if err := policy.Validate(doc); err != nil {
		t.Fatal(err)
	}
	eng := &Engine{
		Policy: staticPolicy{Snapshot{PolicyID: "pol-9", Version: 4, Document: doc}},
		Budget: BudgetFunc(func(context.Context, BudgetQuery) (BudgetVerdict, error) {
			return BudgetVerdict{Action: BudgetAllow, Reason: "under_warn"}, nil
		}),
		Holds:    holds,
		Audit:    chain,
		TenantID: "tenant-a",
		Actor:    "hook",
		Timeout:  time.Second,
	}

	denied, err := eng.Enforce(context.Background(), Proposal{
		Family: "claude-code", Tool: "Bash", Command: "rm -rf /var/data", SessionID: "s1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if denied.Final != "deny" || denied.Version != 4 || denied.Class != ClassDestructiveShell {
		t.Fatalf("denied = %+v", denied)
	}

	done := make(chan Outcome, 1)
	go func() {
		out, err := eng.Enforce(context.Background(), Proposal{
			Family: "opencode", Tool: "bash", Command: "curl https://example.com", SessionID: "s2",
		})
		if err != nil {
			t.Errorf("hold: %v", err)
		}
		done <- out
	}()
	id := waitPending(t, holds.Dir)
	if err := holds.Decide(Approval{Decision: "approve", Approver: "ada"}, id); err != nil {
		t.Fatal(err)
	}
	allowed := <-done
	if allowed.Final != "allow" || allowed.DecidedBy != "approver" {
		t.Fatalf("allowed = %+v", allowed)
	}

	entries, err := chain.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("chain len = %d", len(entries))
	}
	var sawBlock, sawHold, sawRelease bool
	for _, entry := range entries {
		if entry.TenantID != "tenant-a" || entry.Actor != "hook" {
			t.Fatalf("entry = %+v", entry)
		}
		var body map[string]any
		if err := json.Unmarshal(entry.Payload, &body); err != nil {
			t.Fatal(err)
		}
		switch entry.Action {
		case "enforcement.decision":
			if body["result"] == "blocked" && body["decision"] == "deny" {
				sawBlock = true
				proposal, _ := body["proposal"].(map[string]any)
				if proposal["command_class"] != ClassDestructiveShell {
					t.Fatalf("proposal = %#v", proposal)
				}
			}
			if body["result"] == "allowed" && body["decided_by"] == "approver" {
				sawRelease = true
			}
		case "enforcement.hold":
			if body["decision"] == "hold" && body["result"] == "pending" {
				sawHold = true
			}
		default:
			t.Fatalf("action %s", entry.Action)
		}
	}
	if !sawBlock || !sawHold || !sawRelease {
		t.Fatalf("block=%v hold=%v release=%v", sawBlock, sawHold, sawRelease)
	}
}
