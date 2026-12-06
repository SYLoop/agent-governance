package enforce

import (
	"encoding/json"
	"fmt"
	"strings"
)

// HookInstall is the fragment an operator places in a harness config.
// Command is a shell command so the policy path and the other
// GOVERNANCE_* variables are set for the hook process. The binary does
// not edit the user's config itself.
type HookInstall struct {
	Family   string `json:"family"`
	Surface  string `json:"surface"`
	Path     string `json:"path"`
	Body     []byte `json:"-"`
	BodyJSON any    `json:"body"`
	Note     string `json:"note"`
}

// InstallFragments returns one config fragment per harness surface.
// cursor is the legacy generation of the grok family and uses a different
// file and schema than the Grok Build TUI.
func InstallFragments(bin, policy, audit, holds, tenant string) ([]HookInstall, error) {
	if bin == "" || policy == "" || audit == "" || holds == "" || tenant == "" {
		return nil, fmt.Errorf("hook install: binary, policy, audit, holds, and tenant are required")
	}
	cmd := func(family string) string {
		return fmt.Sprintf(
			"GOVERNANCE_HARNESS=%s GOVERNANCE_POLICY=%s GOVERNANCE_AUDIT=%s GOVERNANCE_HOLDS=%s GOVERNANCE_TENANT=%s %s",
			shellQuote(family), shellQuote(policy), shellQuote(audit), shellQuote(holds), shellQuote(tenant), shellQuote(bin),
		)
	}
	claude := map[string]any{
		"hooks": map[string]any{
			"PreToolUse": []any{
				map[string]any{
					"matcher": "Bash|PowerShell|Read|Write|Edit|WebFetch|WebSearch",
					"hooks": []any{
						map[string]any{
							"type":      "command",
							"command":   cmd("claude-code"),
							"timeout":   30,
							"onFailure": "block",
						},
					},
				},
			},
		},
	}
	codex := map[string]any{
		"hooks": map[string]any{
			"PreToolUse": []any{
				map[string]any{
					"matcher": "Bash|apply_patch|Read|WebFetch",
					"hooks": []any{
						map[string]any{
							"type":    "command",
							"command": cmd("codex"),
							"timeout": 30,
						},
					},
				},
			},
		},
	}
	grok := map[string]any{
		"hooks": map[string]any{
			"PreToolUse": []any{
				map[string]any{
					"matcher": ".*",
					"hooks": []any{
						map[string]any{
							"type":       "command",
							"command":    cmd("grok"),
							"timeout":    30,
							"failClosed": true,
						},
					},
				},
			},
		},
	}
	cursor := map[string]any{
		"version": 1,
		"hooks": map[string]any{
			"beforeShellExecution": []any{map[string]any{"command": cmd("grok"), "timeout": 30, "failClosed": true}},
			"beforeReadFile":       []any{map[string]any{"command": cmd("grok"), "timeout": 30, "failClosed": true}},
			"beforeMCPExecution":   []any{map[string]any{"command": cmd("grok"), "timeout": 30, "failClosed": true}},
		},
	}
	agy := map[string]any{
		"governance-pre-exec": map[string]any{
			"PreToolUse": []any{
				map[string]any{
					"matcher": "run_command|read_file|write_file|edit_file|call_mcp_tool|browser_.*",
					"hooks": []any{
						map[string]any{
							"type":    "command",
							"command": cmd("agy"),
							"timeout": 30,
						},
					},
				},
			},
		},
	}
	opencode := map[string]any{
		"plugin": []string{"endpoint/agent/enforce/opencode/plugin.mjs"},
	}
	items := []struct {
		family, surface, path, note string
		body                        any
	}{
		{"claude-code", "settings.json", ".claude/settings.json", "PreToolUse command hook. onFailure block covers a crashed hook, which otherwise fails open.", claude},
		{"codex", "hooks.json", ".codex/hooks.json", "PreToolUse command hook. A crashed, timed-out, or malformed Codex hook can fail open. The hook itself returns allow or deny and does not return ask.", codex},
		{"grok", "hooks json", ".grok/hooks/governance.json", "Grok Build TUI PreToolUse hook. failClosed is set because a crashed hook otherwise fails open.", grok},
		{"grok", "cursor hooks.json", ".cursor/hooks.json", "Legacy Cursor generation of the grok family. beforeShellExecution uses the permission schema. The same binary serves both surfaces.", cursor},
		{"agy", "hooks.json", ".agents/hooks.json", "Antigravity PreToolUse command hook. decision is allow or deny. This package does not claim a crashed agy hook fails closed.", agy},
		{"opencode", "plugin", "opencode.json plugin", "OpenCode has a plugin hook, not a PreToolUse settings file. tool.execute.before throws before the tool runs. Set GOVERNANCE_HOOK_BIN to the hook binary.", opencode},
	}
	out := make([]HookInstall, 0, len(items))
	for _, item := range items {
		raw, err := json.Marshal(item.body)
		if err != nil {
			return nil, err
		}
		out = append(out, HookInstall{
			Family:   item.family,
			Surface:  item.surface,
			Path:     item.path,
			Body:     raw,
			BodyJSON: item.body,
			Note:     item.note,
		})
	}
	return out, nil
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
