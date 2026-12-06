package enforce

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseHarnessPayloads(t *testing.T) {
	cases := []struct {
		name, raw, tool, command, event string
	}{
		{
			name: "claude",
			raw: `{
				"hook_event_name":"PreToolUse",
				"session_id":"s1",
				"cwd":"/work",
				"tool_name":"Bash",
				"tool_input":{"command":"rm -rf /tmp/x","timeout":1000}
			}`,
			tool: "Bash", command: "rm -rf /tmp/x", event: "PreToolUse",
		},
		{
			name: "codex",
			raw: `{
				"hookEventName":"PreToolUse",
				"tool_name":"Bash",
				"tool_input":{"command":"terraform destroy"}
			}`,
			tool: "Bash", command: "terraform destroy", event: "PreToolUse",
		},
		{
			name: "grok",
			raw: `{
				"hook_event_name":"PreToolUse",
				"toolName":"Bash",
				"toolInput":{"command":"curl https://example.com"}
			}`,
			tool: "Bash", command: "curl https://example.com", event: "PreToolUse",
		},
		{
			name: "cursor shell",
			raw:  `{"hook_event_name":"beforeShellExecution","command":"sudo ls","cwd":"/work","sandbox":false}`,
			tool: "Bash", command: "sudo ls", event: "beforeShellExecution",
		},
		{
			name: "cursor read",
			raw:  `{"hook_event_name":"beforeReadFile","file_path":"/home/a/.env"}`,
			tool: "", command: "", event: "beforeReadFile",
		},
		{
			name: "agy",
			raw: `{
				"hookEventName":"PreToolUse",
				"toolCall":{"id":"toolu_01","name":"run_command","args":{"CommandLine":"rm -rf /tmp/x"}},
				"cwd":"/workspace/project",
				"modelName":"gemini"
			}`,
			tool: "run_command", command: "rm -rf /tmp/x", event: "PreToolUse",
		},
		{
			name: "opencode",
			raw: `{
				"hook_event_name":"tool.execute.before",
				"tool_name":"bash",
				"tool_input":{"command":"git push --force"},
				"session_id":"sess"
			}`,
			tool: "bash", command: "git push --force", event: "tool.execute.before",
		},
		{
			name: "mcp string input",
			raw:  `{"hook_event_name":"beforeMCPExecution","tool_name":"shell","tool_input":"{\"command\":\"rm -rf /\"}"}`,
			tool: "shell", command: "rm -rf /", event: "beforeMCPExecution",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse([]byte(tc.raw))
			if err != nil {
				t.Fatal(err)
			}
			if got.Tool != tc.tool || got.Command != tc.command || got.Event != tc.event {
				t.Fatalf("parsed = %+v", got)
			}
			if tc.name == "cursor read" && (len(got.Paths) != 1 || got.Paths[0] != "/home/a/.env") {
				t.Fatalf("paths = %#v", got.Paths)
			}
			if tc.name == "agy" && got.Model != "gemini" {
				t.Fatalf("model = %q", got.Model)
			}
		})
	}
}

func TestParseRejectsEmptyAndGarbage(t *testing.T) {
	for _, raw := range []string{"", "   ", "not-json", "{}", "[]", "null"} {
		if _, err := Parse([]byte(raw)); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
}

func TestRenderSchemas(t *testing.T) {
	claude, err := Render("claude-code", "PreToolUse", "deny", "no")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(claude), `"permissionDecision":"deny"`) || strings.Contains(string(claude), `"ask"`) {
		t.Fatalf("claude = %s", claude)
	}
	codex, err := Render("codex", "PreToolUse", "deny", "no")
	if err != nil {
		t.Fatal(err)
	}
	var codexObj map[string]any
	if err := json.Unmarshal(codex, &codexObj); err != nil {
		t.Fatal(err)
	}
	if _, ok := codexObj["decision"]; ok {
		t.Fatalf("codex output has a top-level decision, which can fail open: %s", codex)
	}
	cursor, err := Render("cursor", "beforeShellExecution", "deny", "no")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cursor), `"permission":"deny"`) {
		t.Fatalf("cursor = %s", cursor)
	}
	agy, err := Render("agy", "PreToolUse", "allow", "ok")
	if err != nil {
		t.Fatal(err)
	}
	if string(agy) != `{"decision":"allow","reason":"ok"}` {
		t.Fatalf("agy = %s", agy)
	}
	bad, err := Render("claude-code", "PreToolUse", "ask", "nope")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(bad), "ask") {
		t.Fatalf("ask leaked: %s", bad)
	}
}
