package local

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const transcriptWithTool = `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"ls"}}]}}
`

func TestStatusRecordsRemovedHookAndUnhookedSession(t *testing.T) {
	h, env := installed(t)
	// An unhooked session: transcript with a tool call, nothing in the ledger.
	dir := filepath.Join(env.Home, ".claude", "projects", "-work")
	_ = os.MkdirAll(dir, 0o700)
	_ = os.WriteFile(filepath.Join(dir, "S-unhooked.jsonl"), []byte(transcriptWithTool), 0o600)
	// The developer removes the hook by hand.
	settings := filepath.Join(env.Home, ".claude", "settings.json")
	_ = os.WriteFile(settings, []byte(`{"hooks":{}}`), 0o600)

	rep, err := Status(h, env, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(rep.Gaps, "\n")
	if rep.Hooks[0].State != "missing" || !strings.Contains(joined, "hook_missing claude-code") || !strings.Contains(joined, "session_unhooked claude-code S-unhooked: 1 tool calls") {
		t.Fatalf("status %+v", rep)
	}
	// Recorded once in the ledger, not on every status call.
	if _, err := Status(h, env, time.Now()); err != nil {
		t.Fatal(err)
	}
	count := map[string]int{}
	for _, r := range records(t, h, "") {
		count[r.Action]++
	}
	if count["gap.hook_missing"] != 1 || count["gap.session_unhooked"] != 1 {
		t.Fatalf("gap records %v", count)
	}
}

func TestEditedHookIsAGap(t *testing.T) {
	h, env := installed(t)
	settings := filepath.Join(env.Home, ".claude", "settings.json")
	raw, _ := os.ReadFile(settings)
	_ = os.WriteFile(settings, []byte(strings.Replace(string(raw), `"onFailure": "block"`, `"onFailure": "continue"`, 1)), 0o600)
	rep, err := Status(h, env, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if rep.Hooks[0].State != "modified" {
		t.Fatalf("onFailure flipped to continue not detected: %+v", rep.Hooks)
	}
}

func TestHookedSessionIsNotAGap(t *testing.T) {
	h, env := installed(t)
	dir := filepath.Join(env.Home, ".claude", "projects", "-work")
	_ = os.MkdirAll(dir, 0o700)
	_ = os.WriteFile(filepath.Join(dir, "s1.jsonl"), []byte(transcriptWithTool), 0o600)
	k := &Hook{Home: h, Harness: "claude-code", Env: env, PID: 1}
	k.Run(t.Context(), ccPayload("s1", "t", "ls"))
	rep, err := Status(h, env, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Gaps) != 0 {
		t.Fatalf("gaps %v", rep.Gaps)
	}
}
