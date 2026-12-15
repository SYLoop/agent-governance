package local

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// transcriptTail is the shape Claude Code 2.1.347 wrote in the rig run
// (testrig/localpack out/claude-code), trimmed to the fields agov reads.
const transcriptTail = `{"type":"user","message":{"role":"user","content":"hi"}}
{"type":"assistant","sessionId":"S1","message":{"id":"m1","model":"claude-opus-5-5","usage":{"input_tokens":1200,"output_tokens":80}}}
{"type":"assistant","sessionId":"S1","message":{"id":"m1","model":"claude-opus-5-5","usage":{"input_tokens":1200,"output_tokens":80}}}
{"type":"cost-state","sessionId":"S1","totalCostUSD":0.0064,"modelUsage":{"claude-opus-5-5":{"inputTokens":1200,"outputTokens":80,"cacheReadInputTokens":0,"cacheCreationInputTokens":0,"costUSD":0.0064}}}
{"type":"cost-state","sessionId":"S1","totalCostUSD":0.0128,"modelUsage":{"claude-opus-5-5":{"inputTokens":2400,"outputTokens":160,"cacheReadInputTokens":10,"cacheCreationInputTokens":5,"costUSD":0.0128}}}
`

func TestClaudeTranscriptUsageReadsLastCostState(t *testing.T) {
	p := filepath.Join(t.TempDir(), "t.jsonl")
	_ = os.WriteFile(p, []byte(transcriptTail), 0o600)
	u, ok, err := ClaudeTranscriptUsage(p)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if u.CostUSD != 0.0128 || u.InputTokens != 2400 || u.OutputTokens != 160 || u.CacheRead != 10 || u.Model != "claude-opus-5-5" || u.SessionID != "S1" {
		t.Fatalf("%+v", u)
	}
	if _, ok, _ := ClaudeTranscriptUsage(filepath.Join(t.TempDir(), "missing")); ok {
		t.Fatal("missing transcript gave usage")
	}
	// Mid-session: assistant usage only, no cost-state yet; duplicate lines of
	// one message count once.
	mid := filepath.Join(t.TempDir(), "mid.jsonl")
	_ = os.WriteFile(mid, []byte(strings.Join(strings.Split(transcriptTail, "\n")[:3], "\n")+"\n"), 0o600)
	u, ok, err = ClaudeTranscriptUsage(mid)
	if err != nil || !ok || u.InputTokens != 1200 || u.OutputTokens != 80 || u.CostUSD != 0 || !strings.Contains(u.Source, "no cost") {
		t.Fatalf("mid-session %+v %v %v", u, ok, err)
	}
}

func TestTokenBudgetHoldsWithoutCost(t *testing.T) {
	h, env := installed(t)
	if err := SaveBudget(h, Budget{SessionTokens: 1000}); err != nil {
		t.Fatal(err)
	}
	mid := filepath.Join(t.TempDir(), "mid.jsonl")
	_ = os.WriteFile(mid, []byte(`{"type":"assistant","sessionId":"S2","message":{"id":"m1","usage":{"input_tokens":1200,"output_tokens":80}}}`+"\n"), 0o600)
	k := &Hook{Home: h, Harness: "claude-code", Env: env, PID: 1, Timeout: 50 * time.Millisecond}
	b, _ := json.Marshal(map[string]any{"session_id": "S2", "hook_event_name": "PreToolUse", "cwd": "/w", "tool_name": "Bash", "tool_use_id": "x", "transcript_path": mid, "tool_input": map[string]any{"command": "ls"}})
	if d, reason := decision(t, k.Run(context.Background(), b)); d != "deny" || !strings.Contains(reason, "1280 tokens of 1000 tokens") {
		t.Fatalf("%s %s", d, reason)
	}
}

func TestSpendWarnsThenHoldsAndSurvivesReopen(t *testing.T) {
	h, env := installed(t)
	if err := SaveBudget(h, Budget{SessionUSD: 0.015}); err != nil {
		t.Fatal(err)
	}
	transcript := filepath.Join(t.TempDir(), "t.jsonl")
	k := &Hook{Home: h, Harness: "claude-code", Env: env, PID: 1, Timeout: 50 * time.Millisecond}
	call := func(id string) (string, string) {
		b, _ := json.Marshal(map[string]any{"session_id": "S1", "hook_event_name": "PreToolUse", "cwd": "/w", "tool_name": "Bash", "tool_use_id": id, "transcript_path": transcript, "tool_input": map[string]any{"command": "ls"}})
		return decision(t, k.Run(context.Background(), b))
	}
	if d, _ := call("a"); d != "allow" {
		t.Fatal("no usage yet: should allow")
	}
	// 0.0128 of 0.015 = 85%: allowed with a one-time warning.
	_ = os.WriteFile(transcript, []byte(transcriptTail), 0o600)
	if d, _ := call("b"); d != "allow" {
		t.Fatal("85% should still allow")
	}
	call("c")
	warns := 0
	for _, r := range records(t, h, "") {
		if r.Action == "spend.warn" {
			warns++
		}
	}
	if warns != 1 {
		t.Fatalf("spend.warn recorded %d times, want 1", warns)
	}
	// Over the cap: held, and with no approver it times out to deny.
	more := strings.Replace(transcriptTail, `"totalCostUSD":0.0128`, `"totalCostUSD":0.02`, 1)
	_ = os.WriteFile(transcript, []byte(more), 0o600)
	d, reason := call("d")
	if d != "deny" || !strings.Contains(reason, "session budget reached") {
		t.Fatalf("over cap: %s %s", d, reason)
	}
	// Durable: a fresh handle sees the same totals.
	sp, err := OpenSpend(h.Ledger())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sp.Close() }()
	s, _, err := sp.Totals(context.Background(), "S1", time.Now())
	if err != nil || s.USD != 0.02 {
		t.Fatalf("reopened total %v %v", s, err)
	}
}

func TestOpenCodeUsageEventsSumPerMessage(t *testing.T) {
	h, env := installed(t)
	k := &Hook{Home: h, Harness: "opencode", Env: env, PID: 1}
	for _, m := range []struct {
		id   string
		cost float64
	}{{"msg1", 0.01}, {"msg2", 0.02}, {"msg2", 0.025}} {
		b, _ := json.Marshal(map[string]any{"hook_event_name": "Usage", "session_id": "ses_1", "message_id": m.id, "model": "anthropic/claude-sonnet-5-5", "cost": m.cost, "tokens": map[string]any{"input": 100, "output": 10}})
		if out := k.Run(context.Background(), b); string(out) != "{}" {
			t.Fatalf("usage event output %s", out)
		}
	}
	sp, _ := OpenSpend(h.Ledger())
	defer func() { _ = sp.Close() }()
	s, _, _ := sp.Totals(context.Background(), "ses_1", time.Now())
	if s.USD < 0.0349 || s.USD > 0.0351 {
		t.Fatalf("session total %v, want 0.035 (msg2 updated, not added)", s)
	}
}
