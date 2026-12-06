package enforce

import "encoding/json"

// Render writes the decision in the harness's hook schema.
// final is allow or deny. Hold is resolved before Render, so the harness
// never sees ask: Codex fail-opens on permissionDecision ask, and a local
// prompt would bypass the team approver.
func Render(family, event, final, reason string) ([]byte, error) {
	if final != "allow" && final != "deny" {
		final = "deny"
		if reason == "" {
			reason = "denied"
		}
	}
	family = canonicalFamily(family)
	switch {
	case cursorEvent(event):
		return json.Marshal(map[string]string{
			"permission":    final,
			"user_message":  reason,
			"agent_message": reason,
		})
	case family == "agy":
		return json.Marshal(map[string]string{
			"decision": final,
			"reason":   reason,
		})
	default:
		// Claude Code and Codex read hookSpecificOutput. Grok treats
		// permissionDecision as canonical when it is present. The OpenCode
		// plugin reads the same field. Unknown extra fields are omitted
		// because Codex fail-opens when a PreToolUse response carries them.
		return json.Marshal(map[string]any{
			"hookSpecificOutput": map[string]string{
				"hookEventName":            "PreToolUse",
				"permissionDecision":       final,
				"permissionDecisionReason": reason,
			},
		})
	}
}

func cursorEvent(event string) bool {
	switch event {
	case "beforeShellExecution", "beforeMCPExecution", "beforeReadFile", "beforeTabFileRead":
		return true
	default:
		return false
	}
}
