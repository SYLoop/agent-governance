package enforce

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yansigit/agent-governance/services/policy"
)

type memAudit struct {
	records []memRec
	fail    bool
}

type memRec struct {
	action  string
	payload map[string]any
}

func (m *memAudit) Append(_ context.Context, _, _, action, _ string, payload []byte, _ time.Time) error {
	if m.fail {
		return errors.New("disk")
	}
	var body map[string]any
	if err := json.Unmarshal(payload, &body); err != nil {
		return err
	}
	m.records = append(m.records, memRec{action: action, payload: body})
	return nil
}

func snap(effect policy.Effect, class string) Snapshot {
	doc := policy.Document{Default: policy.EffectAllow}
	if class != "" {
		doc.Rules = []policy.Rule{{Effect: effect, CommandClass: class}}
	}
	return Snapshot{PolicyID: "pol-1", Version: 3, Document: doc}
}

type staticPolicy struct{ s Snapshot }

func (p staticPolicy) Load() (Snapshot, error) { return p.s, nil }

type errPolicy struct{}

func (errPolicy) Load() (Snapshot, error) { return Snapshot{}, errors.New("missing") }

func engineWith(t *testing.T, pol PolicySource, budget BudgetDecider, holds HoldStore) (*Engine, *memAudit) {
	t.Helper()
	audit := &memAudit{}
	return &Engine{
		Policy:   pol,
		Budget:   budget,
		Holds:    holds,
		Audit:    audit,
		TenantID: "tenant-a",
		Actor:    "hook",
		Timeout:  200 * time.Millisecond,
		Now:      func() time.Time { return time.Date(2026, 12, 6, 1, 2, 3, 0, time.UTC) },
	}, audit
}

func TestEnforceDeniesDestructiveBeforeAnyRun(t *testing.T) {
	eng, audit := engineWith(t, staticPolicy{snap(policy.EffectDeny, ClassDestructiveShell)}, nil, nil)
	out, err := eng.Enforce(context.Background(), Proposal{
		Family: "claude-code", Tool: "Bash", Command: "rm -rf /tmp/tree && touch /tmp/should-not-run", SessionID: "s",
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Final != "deny" || out.Result != "blocked" || out.Class != ClassDestructiveShell || out.DecidedBy != "policy" {
		t.Fatalf("outcome = %+v", out)
	}
	if out.Version != 3 || out.RuleIndex != 0 {
		t.Fatalf("policy pin = version %d rule %d", out.Version, out.RuleIndex)
	}
	if len(audit.records) != 1 || audit.records[0].action != "enforcement.decision" {
		t.Fatalf("audit = %+v", audit.records)
	}
	if audit.records[0].payload["result"] != "blocked" || audit.records[0].payload["decision"] != "deny" {
		t.Fatalf("payload = %#v", audit.records[0].payload)
	}
}

func TestEnforceAllowsUnclassifiedCommand(t *testing.T) {
	eng, audit := engineWith(t, staticPolicy{snap(policy.EffectDeny, ClassDestructiveShell)}, nil, nil)
	out, err := eng.Enforce(context.Background(), Proposal{Family: "cursor", Tool: "Bash", Command: "git status"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Final != "allow" || out.Harness != "grok" || out.Class != "" {
		t.Fatalf("outcome = %+v", out)
	}
	if audit.records[0].payload["decision"] != "allow" {
		t.Fatalf("payload = %#v", audit.records[0].payload)
	}
}

func TestEnforceHoldApprovesAndDenies(t *testing.T) {
	dir := t.TempDir()
	holds := FileHolds{Dir: dir}
	eng, audit := engineWith(t, staticPolicy{snap(policy.EffectHold, ClassNetworkEgress)}, nil, holds)
	done := make(chan Outcome, 1)
	go func() {
		out, err := eng.Enforce(context.Background(), Proposal{Family: "codex", Tool: "Bash", Command: "curl https://example.com", SessionID: "sess"})
		if err != nil {
			t.Errorf("enforce: %v", err)
		}
		done <- out
	}()
	id := waitPending(t, dir)
	if err := holds.Decide(Approval{Decision: "approve", Approver: "ada", Note: "ok"}, id); err != nil {
		t.Fatal(err)
	}
	out := <-done
	if out.Final != "allow" || out.DecidedBy != "approver" || out.Approver != "ada" {
		t.Fatalf("outcome = %+v", out)
	}
	if len(audit.records) != 2 || audit.records[0].action != "enforcement.hold" || audit.records[0].payload["decision"] != "hold" {
		t.Fatalf("audit = %+v %+v", audit.records[0].action, audit.records[0].payload["decision"])
	}
	if audit.records[1].payload["result"] != "allowed" || audit.records[1].payload["approver"] != "ada" {
		t.Fatalf("final payload = %#v", audit.records[1].payload)
	}

	eng2, _ := engineWith(t, staticPolicy{snap(policy.EffectHold, ClassNetworkEgress)}, nil, holds)
	done = make(chan Outcome, 1)
	go func() {
		out, err := eng2.Enforce(context.Background(), Proposal{Family: "codex", Tool: "Bash", Command: "curl https://example.com"})
		if err != nil {
			t.Errorf("enforce: %v", err)
		}
		done <- out
	}()
	id = waitPending(t, dir)
	if err := holds.Decide(Approval{Decision: "deny", Approver: "ada"}, id); err != nil {
		t.Fatal(err)
	}
	out = <-done
	if out.Final != "deny" || out.DecidedBy != "approver" || out.Result != "blocked" {
		t.Fatalf("deny outcome = %+v", out)
	}
}

func TestEnforceHoldTimeoutDenies(t *testing.T) {
	holds := FileHolds{Dir: t.TempDir()}
	eng, audit := engineWith(t, staticPolicy{snap(policy.EffectHold, ClassPrivilegedOps)}, nil, holds)
	eng.Timeout = 80 * time.Millisecond
	out, err := eng.Enforce(context.Background(), Proposal{Family: "agy", Tool: "Bash", Command: "sudo ls"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Final != "deny" || out.DecidedBy != "timeout" || out.Result != "blocked" {
		t.Fatalf("outcome = %+v", out)
	}
	last := audit.records[len(audit.records)-1]
	if last.payload["decided_by"] != "timeout" {
		t.Fatalf("payload = %#v", last.payload)
	}
}

func TestEnforceIgnoresInvalidApprovalUntilTimeout(t *testing.T) {
	dir := t.TempDir()
	holds := FileHolds{Dir: dir}
	eng, _ := engineWith(t, staticPolicy{snap(policy.EffectHold, ClassNetworkEgress)}, nil, holds)
	eng.Timeout = 120 * time.Millisecond
	go func() {
		deadline := time.Now().Add(time.Second)
		var id string
		for time.Now().Before(deadline) && id == "" {
			id = openPending(t, dir)
			time.Sleep(10 * time.Millisecond)
		}
		if id == "" {
			return
		}
		_ = writeNew(filepath.Join(dir, "decisions", id+".json"), []byte(`{"decision":"maybe"}`))
	}()
	out, err := eng.Enforce(context.Background(), Proposal{Tool: "Bash", Command: "curl https://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if out.DecidedBy != "timeout" {
		t.Fatalf("outcome = %+v", out)
	}
}

func TestEnforceBudgetHoldAndWarn(t *testing.T) {
	dir := t.TempDir()
	holds := FileHolds{Dir: dir}
	budget := BudgetFunc(func(context.Context, BudgetQuery) (BudgetVerdict, error) {
		return BudgetVerdict{Action: BudgetHold, Reason: "cap_reached"}, nil
	})
	eng, _ := engineWith(t, staticPolicy{snap(policy.EffectAllow, "")}, budget, holds)
	done := make(chan Outcome, 1)
	go func() {
		out, err := eng.Enforce(context.Background(), Proposal{Family: "claude-code", Tool: "Bash", Command: "ls", UserID: "u"})
		if err != nil {
			t.Errorf("enforce: %v", err)
		}
		done <- out
	}()
	id := waitPending(t, dir)
	if err := holds.Decide(Approval{Decision: "deny", Approver: "ada"}, id); err != nil {
		t.Fatal(err)
	}
	out := <-done
	if out.Final != "deny" || out.DecidedBy != "approver" || out.BudgetAct != BudgetHold {
		t.Fatalf("outcome = %+v", out)
	}

	warn := BudgetFunc(func(context.Context, BudgetQuery) (BudgetVerdict, error) {
		return BudgetVerdict{Action: BudgetWarn, Reason: "warn_threshold"}, nil
	})
	eng2, audit := engineWith(t, staticPolicy{snap(policy.EffectAllow, "")}, warn, nil)
	out, err := eng2.Enforce(context.Background(), Proposal{Tool: "Bash", Command: "ls"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Final != "allow" || out.BudgetAct != BudgetWarn {
		t.Fatalf("warn outcome = %+v", out)
	}
	budgetBody, _ := audit.records[0].payload["budget"].(map[string]any)
	if budgetBody["action"] != "warn" {
		t.Fatalf("budget = %#v", audit.records[0].payload["budget"])
	}
}

func TestEnforcePolicyDenyBeatsBudgetAllow(t *testing.T) {
	called := false
	budget := BudgetFunc(func(context.Context, BudgetQuery) (BudgetVerdict, error) {
		called = true
		return BudgetVerdict{Action: BudgetAllow, Reason: "under_warn"}, nil
	})
	eng, _ := engineWith(t, staticPolicy{snap(policy.EffectDeny, ClassForcePush)}, budget, FileHolds{Dir: t.TempDir()})
	out, err := eng.Enforce(context.Background(), Proposal{Tool: "Bash", Command: "git push --force"})
	if err != nil {
		t.Fatal(err)
	}
	if !called || out.Final != "deny" || out.DecidedBy != "policy" || out.HoldID != "" {
		t.Fatalf("outcome = %+v called=%v", out, called)
	}
}

func TestEnforceFailClosed(t *testing.T) {
	eng, audit := engineWith(t, errPolicy{}, nil, nil)
	out, err := eng.Enforce(context.Background(), Proposal{Tool: "Bash", Command: "ls"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Final != "deny" || out.DecidedBy != "fail-closed" {
		t.Fatalf("outcome = %+v", out)
	}
	if audit.records[0].payload["result"] != "blocked" {
		t.Fatalf("payload = %#v", audit.records[0].payload)
	}

	badBudget := BudgetFunc(func(context.Context, BudgetQuery) (BudgetVerdict, error) {
		return BudgetVerdict{}, errors.New("down")
	})
	eng2, _ := engineWith(t, staticPolicy{snap(policy.EffectAllow, "")}, badBudget, nil)
	out, err = eng2.Enforce(context.Background(), Proposal{Tool: "Bash", Command: "ls"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Final != "deny" || out.Reason != "budget decision failed" {
		t.Fatalf("outcome = %+v", out)
	}

	unknown := BudgetFunc(func(context.Context, BudgetQuery) (BudgetVerdict, error) {
		return BudgetVerdict{Action: "block"}, nil
	})
	eng3, _ := engineWith(t, staticPolicy{snap(policy.EffectAllow, "")}, unknown, nil)
	out, err = eng3.Enforce(context.Background(), Proposal{Tool: "Bash", Command: "ls"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Final != "deny" || out.DecidedBy != "fail-closed" {
		t.Fatalf("outcome = %+v", out)
	}

	eng4, _ := engineWith(t, staticPolicy{snap(policy.EffectHold, ClassNetworkEgress)}, nil, nil)
	out, err = eng4.Enforce(context.Background(), Proposal{Tool: "Bash", Command: "curl https://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Final != "deny" || out.DecidedBy != "fail-closed" {
		t.Fatalf("missing store outcome = %+v", out)
	}

	audit.fail = true
	eng5, _ := engineWith(t, staticPolicy{snap(policy.EffectAllow, "")}, nil, nil)
	eng5.Audit = audit
	out, err = eng5.Enforce(context.Background(), Proposal{Tool: "Bash", Command: "ls"})
	if err == nil || out.Final != "deny" {
		t.Fatalf("audit failure outcome=%+v err=%v", out, err)
	}
}

func TestExamplePolicyValidates(t *testing.T) {
	snap, err := (FilePolicy{Path: "policy.example.json"}).Load()
	if err != nil {
		t.Fatal(err)
	}
	if snap.Version != 1 || len(snap.Document.Rules) != 8 {
		t.Fatalf("snapshot = %+v", snap)
	}
}

func waitPending(t *testing.T, dir string) string {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if id := openPending(t, dir); id != "" {
			return id
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("pending hold did not appear")
	return ""
}

func TestEnforceKillDeniesBeforePolicy(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "kill-block.json")
	raw, err := json.Marshal(BlockFile{Sessions: []string{"sess-killed"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	eng, audit := engineWith(t, staticPolicy{snap(policy.EffectAllow, "")}, nil, nil)
	eng.Kill = FileKill{Path: path}
	out, err := eng.Enforce(context.Background(), Proposal{
		Family: "claude-code", Tool: "Bash", Command: "ls", SessionID: "sess-killed",
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Final != "deny" || out.DecidedBy != "kill" || out.Reason != "kill switch" {
		t.Fatalf("outcome = %+v", out)
	}
	if len(audit.records) != 1 || audit.records[0].payload["decided_by"] != "kill" {
		t.Fatalf("audit = %+v", audit.records)
	}
	other, err := eng.Enforce(context.Background(), Proposal{
		Family: "claude-code", Tool: "Bash", Command: "ls", SessionID: "sess-other",
	})
	if err != nil {
		t.Fatal(err)
	}
	if other.Final != "allow" || other.DecidedBy != "policy" {
		t.Fatalf("other session = %+v", other)
	}
	eng.Kill = FileKill{Path: filepath.Join(dir, "missing.json")}
	blocked, err := eng.Enforce(context.Background(), Proposal{
		Family: "claude-code", Tool: "Bash", Command: "ls", SessionID: "sess-other",
	})
	if err != nil {
		t.Fatal(err)
	}
	if blocked.Final != "deny" || blocked.DecidedBy != "fail-closed" || blocked.Reason != "kill switch could not be read" {
		t.Fatalf("missing file = %+v", blocked)
	}
}

func openPending(t *testing.T, dir string) string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, "pending", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, match := range matches {
		base := filepath.Base(match)
		id := base[:len(base)-len(".json")]
		_, err := os.Stat(filepath.Join(dir, "decisions", id+".json"))
		if errors.Is(err, os.ErrNotExist) {
			return id
		}
	}
	return ""
}
