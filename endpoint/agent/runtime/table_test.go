package runtime

import (
	"testing"
	"time"

	"github.com/yansigit/agent-governance/contracts/control"
)

func TestPendingBlockIgnoresStaleClear(t *testing.T) {
	tab := NewTable()
	now := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	if err := tab.Start("s1", "claude-code", now); err != nil {
		t.Fatal(err)
	}
	tab.BlockLocal(control.ScopeEndpoint)
	tab.Apply(false, false, now.Add(-time.Minute))
	tenant, endpoint := tab.Blocked()
	if tenant || !endpoint {
		t.Fatalf("blocked tenant=%v endpoint=%v", tenant, endpoint)
	}
	if err := tab.Start("s2", "claude-code", now); err != ErrBlocked {
		t.Fatalf("start = %v", err)
	}
	if len(tab.StopAll(now)) != 1 {
		t.Fatal("expected the running session to stop")
	}
	tab.Apply(false, true, now.Add(time.Second))
	tab.Apply(false, false, now.Add(-time.Second))
	if _, endpoint = tab.Blocked(); !endpoint {
		t.Fatal("stale clear dropped the server block")
	}
	tab.Apply(false, false, now.Add(2*time.Second))
	if _, endpoint = tab.Blocked(); endpoint {
		t.Fatal("release did not clear")
	}
	if err := tab.Start("s3", "codex", now.Add(3*time.Second)); err != nil {
		t.Fatal(err)
	}
}

func TestPendingBlockClearsOnceControlPlaneMovesOn(t *testing.T) {
	tab := NewTable()
	tab.BlockLocal(control.ScopeEndpoint)
	tab.Apply(false, false, time.Now().Add(-time.Second))
	if _, endpoint := tab.Blocked(); !endpoint {
		t.Fatal("stale snapshot cleared a local stop")
	}
	tab.Apply(false, false, time.Now().Add(time.Second))
	if _, endpoint := tab.Blocked(); endpoint {
		t.Fatal("a later empty snapshot left the local stop engaged")
	}
}
