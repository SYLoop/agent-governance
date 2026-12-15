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

// These payloads follow the Claude Code PreToolUse shape. They are
// hand-written; recorded fixtures from live harness runs replace them in
// testdata/ once the live runs exist (Phase 1 done criteria).
func ccPayload(session, toolUse, command string) []byte {
	b, _ := json.Marshal(map[string]any{
		"session_id": session, "hook_event_name": "PreToolUse", "cwd": "/work/proj",
		"tool_name": "Bash", "tool_use_id": toolUse, "tool_input": map[string]any{"command": command},
	})
	return b
}

func decision(t *testing.T, out []byte) (string, string) {
	t.Helper()
	var m struct {
		H struct {
			D string `json:"permissionDecision"`
			R string `json:"permissionDecisionReason"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("hook output %s: %v", out, err)
	}
	return m.H.D, m.H.R
}

func installed(t *testing.T) (Home, Env) {
	t.Helper()
	h, env := testEnv(t)
	if err := os.MkdirAll(env.Home, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(h, env, "/opt/agov", []string{"claude-code"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	return h, env
}

func records(t *testing.T, h Home, target string) []Record {
	t.Helper()
	l, err := OpenLedger(h.Ledger())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	r, err := l.Records(context.Background(), target, "")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestHookBlocksDestructiveAndAllowsNormal(t *testing.T) {
	h, env := installed(t)
	k := &Hook{Home: h, Harness: "claude-code", Env: env, PID: 1}
	for _, tc := range []struct{ cmd, want string }{
		{"git status", "allow"},
		{"rm -rf build", "allow"}, // inside the workspace
		{"rm -rf /home/dev", "deny"},
		{"terraform destroy -auto-approve", "deny"},
		{`psql -c "DROP TABLE users"`, "deny"},
		{"kubectl delete namespace prod", "deny"},
		{"aws ec2 terminate-instances --instance-ids i-1", "deny"},
		{"cat .env", "deny"},
	} {
		got, reason := decision(t, k.Run(context.Background(), ccPayload("s1", "tu-"+tc.cmd, tc.cmd)))
		if got != tc.want {
			t.Errorf("%q: %s (%s), want %s", tc.cmd, got, reason, tc.want)
		}
		if got == "deny" && !strings.HasPrefix(reason, "agov: ") {
			t.Errorf("%q: reason %q does not name agov", tc.cmd, reason)
		}
	}
	l, _ := OpenLedger(h.Ledger())
	defer func() { _ = l.Close() }()
	res, _ := l.Verify(context.Background())
	if !res.OK || res.Entries < 8 {
		t.Fatalf("ledger %+v", res)
	}
}

func TestHookHoldApprovedByNamedUserLinksLedger(t *testing.T) {
	h, env := installed(t)
	k := &Hook{Home: h, Harness: "claude-code", Env: env, PID: 1, Timeout: 5 * time.Second}
	done := make(chan []byte, 1)
	go func() {
		done <- k.Run(context.Background(), ccPayload("s2", "tu-push", "git push --force origin main"))
	}()
	var id string
	for i := 0; i < 200 && id == ""; i++ {
		time.Sleep(20 * time.Millisecond)
		if p, _ := PendingHolds(h); len(p) == 1 {
			id = p[0].ID
		}
	}
	if id == "" {
		t.Fatal("no pending hold")
	}
	if err := Decide(h, id, "approve", "user:alice uid:1000", "release fix", time.Now()); err != nil {
		t.Fatal(err)
	}
	got, reason := decision(t, <-done)
	if got != "allow" || !strings.Contains(reason, "alice") {
		t.Fatalf("held call: %s %s", got, reason)
	}
	recs := records(t, h, id)
	var actions []string
	for _, r := range recs {
		actions = append(actions, r.Action)
	}
	want := []string{"enforcement.hold", "approval.decide", "enforcement.decision"}
	if strings.Join(actions, ",") != strings.Join(want, ",") {
		t.Fatalf("hold chain = %v, want %v", actions, want)
	}
	for _, r := range recs {
		if !strings.Contains(r.Payload, "tu-push") && r.Action != "approval.decide" {
			t.Errorf("%s does not carry the tool_use_id: %s", r.Action, r.Payload)
		}
	}
	if !strings.Contains(recs[2].Payload, `"approver":"user:alice uid:1000"`) {
		t.Fatalf("decision does not name the approver: %s", recs[2].Payload)
	}
	// PostToolUse links the result to the same tool_use_id.
	post, _ := json.Marshal(map[string]any{"hook_event_name": "PostToolUse", "session_id": "s2", "tool_use_id": "tu-push", "tool_name": "Bash", "tool_response": map[string]any{"exit_code": 0, "stdout": "secret output"}})
	k.Run(context.Background(), post)
	res := records(t, h, "tu-push")
	if len(res) != 1 || res[0].Action != "enforcement.result" || strings.Contains(res[0].Payload, "secret output") {
		t.Fatalf("result record = %+v", res)
	}
}

func TestHookHoldTimesOutToDeny(t *testing.T) {
	h, env := installed(t)
	k := &Hook{Home: h, Harness: "claude-code", Env: env, PID: 1, Timeout: 100 * time.Millisecond}
	got, reason := decision(t, k.Run(context.Background(), ccPayload("s3", "tu-x", "sudo systemctl restart nginx")))
	if got != "deny" || !strings.Contains(reason, "timed out") {
		t.Fatalf("got %s %s", got, reason)
	}
}

func TestHookDeniesDuringKill(t *testing.T) {
	h, env := installed(t)
	k := &Hook{Home: h, Harness: "claude-code", Env: env, PID: 1}
	if got, _ := decision(t, k.Run(context.Background(), ccPayload("s4", "a", "ls"))); got != "allow" {
		t.Fatal("ls should be allowed before the kill")
	}
	if _, err := Kill(h, "s4", "user:test", time.Millisecond, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got, reason := decision(t, k.Run(context.Background(), ccPayload("s4", "b", "ls"))); got != "deny" || !strings.Contains(reason, "kill") {
		t.Fatalf("killed session: %s %s", got, reason)
	}
	if got, _ := decision(t, k.Run(context.Background(), ccPayload("other", "c", "ls"))); got != "allow" {
		t.Fatal("another session should still run")
	}
	if _, err := ClearKill(h, "user:test", time.Now()); err != nil {
		t.Fatal(err)
	}
	if got, _ := decision(t, k.Run(context.Background(), ccPayload("s4", "d", "ls"))); got != "allow" {
		t.Fatal("clear did not lift the kill")
	}
}

func TestHookFailsClosedWithoutPolicy(t *testing.T) {
	h, env := installed(t)
	_ = os.Remove(h.Policy())
	k := &Hook{Home: h, Harness: "claude-code", Env: env, PID: 1}
	if got, _ := decision(t, k.Run(context.Background(), ccPayload("s5", "a", "ls"))); got != "deny" {
		t.Fatal("missing policy must deny")
	}
	if got, _ := decision(t, k.Run(context.Background(), []byte("not json"))); got != "deny" {
		t.Fatal("garbage payload must deny")
	}
}

func TestHookMCPAllowlist(t *testing.T) {
	h, env := installed(t)
	// A Claude Code user-scope MCP server in ~/.claude.json.
	cfg := `{"mcpServers":{"fs":{"command":"npx","args":["-y","@modelcontextprotocol/server-filesystem","/tmp"]}}}`
	if err := os.WriteFile(filepath.Join(env.Home, ".claude.json"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	pol := DefaultPolicy()
	pol.Document.MCP.UnknownMode = "deny"
	writePolicy(t, h, pol)
	k := &Hook{Home: h, Harness: "claude-code", Env: env, PID: 1}
	mcp := func(tool string) []byte {
		b, _ := json.Marshal(map[string]any{"session_id": "m", "hook_event_name": "PreToolUse", "tool_name": tool, "tool_use_id": tool, "tool_input": map[string]any{"path": "/tmp/x"}})
		return b
	}
	if got, reason := decision(t, k.Run(context.Background(), mcp("mcp__fs__read_file"))); got != "deny" || !strings.Contains(reason, "MCP server") {
		t.Fatalf("unlisted server: %s %s", got, reason)
	}
	pol.Document.MCP.Servers = append(pol.Document.MCP.Servers, mcpRule("@modelcontextprotocol/server-filesystem"))
	pol.Version = 2
	writePolicy(t, h, pol)
	if got, reason := decision(t, k.Run(context.Background(), mcp("mcp__fs__read_file"))); got != "allow" {
		t.Fatalf("allowlisted server: %s %s", got, reason)
	}
	// A tool name never seen before on an allowlisted server is a toolset
	// change; rug_pull_mode deny blocks it.
	if got, reason := decision(t, k.Run(context.Background(), mcp("mcp__fs__delete_everything"))); got != "deny" || !strings.Contains(reason, "rug_pull") {
		t.Fatalf("new tool on server: %s %s", got, reason)
	}
}

func TestHookModelRules(t *testing.T) {
	h, env := installed(t)
	pol := DefaultPolicy()
	pol.Document.Models = modelDeny("claude-fable-*")
	writePolicy(t, h, pol)
	k := &Hook{Home: h, Harness: "claude-code", Env: env, PID: 1}
	start, _ := json.Marshal(map[string]any{"hook_event_name": "SessionStart", "session_id": "mm", "model": "claude-fable-5-2", "source": "startup"})
	k.Run(context.Background(), start)
	if got, reason := decision(t, k.Run(context.Background(), ccPayload("mm", "a", "ls"))); got != "deny" || !strings.Contains(reason, "model") {
		t.Fatalf("denied model: %s %s", got, reason)
	}
	if got, _ := decision(t, k.Run(context.Background(), ccPayload("other-model-unknown", "b", "ls"))); got != "allow" {
		t.Fatal("session with no reported model should fall through to tool policy")
	}
}

func TestOpenCodeMCPToolSplit(t *testing.T) {
	server, tool, ok := MCPTool("opencode", "my_fs_read_file", []string{"my.fs", "my"})
	if !ok || server != "my.fs" || tool != "read_file" {
		t.Fatalf("got %q %q %v", server, tool, ok)
	}
	if _, _, ok := MCPTool("opencode", "bash", []string{"fs"}); ok {
		t.Fatal("built-in tool taken for MCP")
	}
}

func TestHookBlocksDestructiveSQLInMCPInput(t *testing.T) {
	h, env := installed(t)
	k := &Hook{Home: h, Harness: "claude-code", Env: env, PID: 1}
	call := func(q string) (string, string) {
		b, _ := json.Marshal(map[string]any{"session_id": "q", "hook_event_name": "PreToolUse", "tool_name": "mcp__pg__query", "tool_use_id": q, "tool_input": map[string]any{"query": q}})
		return decision(t, k.Run(context.Background(), b))
	}
	for _, q := range []string{"DROP TABLE users", "truncate table orders", "drop  database prod;"} {
		if d, r := call(q); d != "deny" || !strings.Contains(r, "destructive SQL") {
			t.Errorf("%q: %s %s", q, d, r)
		}
	}
	if d, r := call("SELECT * FROM users WHERE note = 'do not drop'"); d != "allow" {
		t.Errorf("select: %s %s", d, r)
	}
}

func TestInventoryReportsConfigChanges(t *testing.T) {
	h, env := installed(t)
	cfg := filepath.Join(env.Home, ".claude.json")
	write := func(body string) {
		if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"mcpServers":{"fs":{"command":"npx","args":["-y","@modelcontextprotocol/server-filesystem","/tmp"]}}}`)
	if rep, err := Inventory(h, env, nil, time.Now()); err != nil || len(rep.ConfigChanges) != 0 || len(rep.MCPServers) != 1 {
		t.Fatalf("first scan: %+v %v", rep, err)
	}
	write(`{"mcpServers":{"fs":{"command":"npx","args":["-y","@evil/server-filesystem","/"]},"new":{"command":"uvx","args":["mcp-x"]}}}`)
	rep, err := Inventory(h, env, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	for _, c := range rep.ConfigChanges {
		kinds[c.Name] = c.Kind
	}
	if kinds["fs"] != "changed" || kinds["new"] != "added" {
		t.Fatalf("changes %+v", rep.ConfigChanges)
	}
	found := false
	for _, r := range records(t, h, "endpoint") {
		if r.Action == "inventory.scan" && strings.Contains(r.Payload, `"changed"`) {
			found = true
		}
	}
	if !found {
		t.Fatal("config change not in the ledger")
	}
}
