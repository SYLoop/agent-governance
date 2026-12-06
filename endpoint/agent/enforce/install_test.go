package enforce

import (
	"os"
	"strings"
	"testing"
)

func TestInstallFragmentsNameRealMechanisms(t *testing.T) {
	items, err := InstallFragments("/usr/local/bin/governance-hook", "/etc/policy.json", "/var/audit.jsonl", "/var/holds", "tenant-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 6 {
		t.Fatalf("fragments = %d", len(items))
	}
	joined := map[string]string{}
	for _, item := range items {
		joined[item.Family+" "+item.Surface] = string(item.Body) + item.Note
	}
	checks := map[string][]string{
		"claude-code settings.json": {"PreToolUse", "onFailure", "block", "GOVERNANCE_HARNESS='claude-code'"},
		"codex hooks.json":          {"PreToolUse", "GOVERNANCE_HARNESS='codex'", "fail open"},
		"grok hooks json":           {"PreToolUse", "failClosed", "GOVERNANCE_HARNESS='grok'"},
		"grok cursor hooks.json":    {"beforeShellExecution", "beforeReadFile", "beforeMCPExecution", "failClosed"},
		"agy hooks.json":            {"run_command", "GOVERNANCE_HARNESS='agy'", "PreToolUse"},
		"opencode plugin":           {"plugin.mjs", "tool.execute.before"},
	}
	for key, phrases := range checks {
		body, ok := joined[key]
		if !ok {
			t.Fatalf("missing %s", key)
		}
		for _, phrase := range phrases {
			if !strings.Contains(body, phrase) {
				t.Errorf("%s missing %q\n%s", key, phrase, body)
			}
		}
	}
}

func TestOpenCodePluginSourceBlocksByThrowing(t *testing.T) {
	body, err := os.ReadFile("opencode/plugin.mjs")
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, phrase := range []string{
		`"tool.execute.before"`,
		`ctx.tool.hook("execute.before"`,
		"throw new Error",
		"GOVERNANCE_HARNESS: \"opencode\"",
		"spawnSync",
	} {
		if !strings.Contains(text, phrase) {
			t.Errorf("plugin missing %q", phrase)
		}
	}
}
