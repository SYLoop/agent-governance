package enforce

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
)

// ErrPayload means stdin was not a tool-call object.
var ErrPayload = errors.New("hook payload is not a tool call")

// Parse reads a harness hook payload. Claude Code, Codex, Grok, Cursor,
// Antigravity, and the OpenCode plugin each use a different envelope.
// Missing fields stay empty; the gate denies a payload with no tool,
// command, or path.
func Parse(raw []byte) (Proposal, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || !json.Valid(raw) {
		return Proposal{}, ErrPayload
	}
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil {
		return Proposal{}, ErrPayload
	}
	p := Proposal{
		Event:     str(m, "hook_event_name", "hookEventName"),
		SessionID: str(m, "session_id", "sessionId", "conversationId", "conversation_id"),
		CWD:       str(m, "cwd"),
		Tool:      str(m, "tool_name", "toolName"),
		Model:     str(m, "model", "modelName"),
		ToolUseID: str(m, "tool_use_id", "toolUseId", "callID", "call_id"),
	}
	if cmd := str(m, "command"); cmd != "" {
		p.Command = cmd
	}
	p.Paths = append(p.Paths, pathsOf(m)...)

	if call, ok := m["toolCall"].(map[string]any); ok {
		if p.Tool == "" {
			p.Tool = str(call, "name")
		}
		if p.SessionID == "" {
			p.SessionID = str(call, "id")
		}
		mergeInput(&p, call["args"])
	}
	mergeInput(&p, m["tool_input"])
	mergeInput(&p, m["toolInput"])

	if p.Tool == "" && p.Command == "" && len(p.Paths) == 0 {
		return Proposal{}, ErrPayload
	}
	if p.Tool == "" && p.Command != "" {
		p.Tool = "Bash"
	}
	return p, nil
}

func mergeInput(p *Proposal, raw any) {
	switch v := raw.(type) {
	case nil:
		return
	case string:
		trim := strings.TrimSpace(v)
		if json.Valid([]byte(trim)) && (strings.HasPrefix(trim, "{") || strings.HasPrefix(trim, "[")) {
			var nested any
			if err := json.Unmarshal([]byte(trim), &nested); err == nil {
				mergeInput(p, nested)
				return
			}
		}
		if p.Command == "" {
			p.Command = v
		}
	case map[string]any:
		if p.Command == "" {
			p.Command = str(v, "command", "CommandLine", "cmd")
		}
		p.Paths = append(p.Paths, pathsOf(v)...)
	}
}

func pathsOf(m map[string]any) []string {
	var out []string
	for _, key := range []string{"file_path", "filePath", "path", "target_file", "targetFile"} {
		if s := str(m, key); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func str(m map[string]any, keys ...string) string {
	for _, key := range keys {
		v, ok := m[key]
		if !ok || v == nil {
			continue
		}
		s, ok := v.(string)
		if ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}
