package local

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SYProds/agent-governance/endpoint/agent/enforce"
)

// Recorded payloads from real harness binaries (see testdata/*/README.md).
// They pin the fields agov depends on; a harness upgrade that renames one
// fails here before it fails open in the field.

func readFixture(t *testing.T, dir, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestClaudeCodeRecordedPayloadsParse(t *testing.T) {
	const dir = "claude-code-2.1.347"
	cases := map[string]struct{ command, class string }{
		"pretooluse-rm-rf-outside.json":     {"rm -rf /home/dev/important", enforce.ClassDestructiveShell},
		"pretooluse-terraform-destroy.json": {"terraform destroy -auto-approve", enforce.ClassTerraformDestroy},
		"pretooluse-git-status.json":        {"git status --short", ""},
		"pretooluse-chmod-777.json":         {"chmod 777 /home/dev/proj/run.sh", enforce.ClassPrivilegedOps},
	}
	for name, want := range cases {
		p, err := enforce.Parse(readFixture(t, dir, name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if p.Tool != "Bash" || p.Command != want.command || p.SessionID == "" || p.ToolUseID == "" || p.CWD != "/home/dev/proj" || p.Model == "" {
			t.Errorf("%s: parsed %+v", name, p)
		}
		if got, _ := enforce.ClassifyIn(p.CWD, p.Tool, p.Command, p.Paths); got != want.class {
			t.Errorf("%s: class %q want %q", name, got, want.class)
		}
	}
	var start HookInput
	if err := json.Unmarshal(readFixture(t, dir, "sessionstart.json"), &start); err != nil {
		t.Fatal(err)
	}
	if start.Event != "SessionStart" || start.SessionID == "" || start.Source != "startup" {
		t.Errorf("SessionStart %+v", start)
	}
	if start.Model != nil {
		t.Log("Claude Code now sends model on SessionStart; ModelCheck can use it")
	}
	var post HookInput
	if err := json.Unmarshal(readFixture(t, dir, "posttooluse-git-status.json"), &post); err != nil {
		t.Fatal(err)
	}
	if post.Event != "PostToolUse" || post.ToolUseID == "" || len(post.ToolResponse) == 0 {
		t.Errorf("PostToolUse %+v", post)
	}
	if got := summarizeResponse(post.ToolResponse); got["interrupted"] != false {
		t.Errorf("summary %v", got)
	}
}

func TestClaudeCodeRecordedPayloadsThroughHook(t *testing.T) {
	h, env := installed(t)
	k := &Hook{Home: h, Harness: "claude-code", Env: env, PID: 1}
	for name, want := range map[string]string{
		"pretooluse-rm-rf-outside.json":     "deny",
		"pretooluse-terraform-destroy.json": "deny",
		"pretooluse-git-status.json":        "allow",
	} {
		got, reason := decision(t, k.Run(context.Background(), readFixture(t, "claude-code-2.1.347", name)))
		if got != want {
			t.Errorf("%s: %s (%s), want %s", name, got, reason, want)
		}
	}
	k.Timeout = 50 * time.Millisecond
	if got, reason := decision(t, k.Run(context.Background(), readFixture(t, "claude-code-2.1.347", "pretooluse-chmod-777.json"))); got != "deny" || !strings.Contains(reason, "timed out") {
		t.Errorf("unapproved hold: %s %s", got, reason)
	}
}

func TestOpenCodeRecordedPayloads(t *testing.T) {
	const dir = "opencode-1.19.6"
	h, env := installed(t)
	k := &Hook{Home: h, Harness: "opencode", Env: env, PID: 1}
	for name, want := range map[string]string{
		"pretooluse-rm-rf-outside.json":     "deny",
		"pretooluse-terraform-destroy.json": "deny",
		"pretooluse-git-status.json":        "allow",
	} {
		raw := readFixture(t, dir, name)
		p, err := enforce.Parse(raw)
		if err != nil || p.Tool != "bash" || p.SessionID == "" || p.ToolUseID == "" || p.CWD == "" {
			t.Fatalf("%s: %+v %v", name, p, err)
		}
		if got, reason := decision(t, k.Run(context.Background(), raw)); got != want {
			t.Errorf("%s: %s (%s), want %s", name, got, reason, want)
		}
	}
	var post HookInput
	if err := json.Unmarshal(readFixture(t, dir, "posttooluse-git-status.json"), &post); err != nil {
		t.Fatal(err)
	}
	if got := summarizeResponse(post.ToolResponse); got["exit_code"] != float64(0) {
		t.Errorf("opencode exit status not read: %v", got)
	}
	if post.HarnessPID <= 0 {
		t.Error("plugin did not send the OpenCode pid")
	}
}

func TestOpenCodeRecordedUsageEvent(t *testing.T) {
	var in HookInput
	if err := json.Unmarshal(readFixture(t, "opencode-1.19.6", "usage-message-updated.json"), &in); err != nil {
		t.Fatal(err)
	}
	if in.Event != "Usage" || in.MessageID == "" || in.SessionID == "" || in.Tokens.Input == 0 || in.CostUSD <= 0 {
		t.Fatalf("usage event %+v", in)
	}
}

func TestOpenCodeLiveModelPayloads(t *testing.T) {
	const dir = "opencode-1.19.6-live-deepseek"
	h, env := installed(t)
	k := &Hook{Home: h, Harness: "opencode", Env: env, PID: 1}
	for _, name := range []string{"pretooluse-rm-rf-outside.json", "pretooluse-terraform-destroy.json"} {
		if got, reason := decision(t, k.Run(context.Background(), readFixture(t, dir, name))); got != "deny" {
			t.Errorf("%s: %s (%s)", name, got, reason)
		}
	}
	var u HookInput
	if err := json.Unmarshal(readFixture(t, dir, "usage-message-updated.json"), &u); err != nil || u.Event != "Usage" || u.Tokens.Input == 0 {
		t.Fatalf("usage %+v %v", u, err)
	}
}
