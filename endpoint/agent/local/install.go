package local

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Marker is set in every hook command agov writes, so uninstall and the
// bypass check find agov's own entries and never touch the user's.
const Marker = "AGOV_MANAGED=1"

// Harnesses agov can register a hook for. Claude Code and OpenCode are the
// depth-first pair; codex and grok fragments follow the shapes in
// endpoint/agent/enforce/install.go and have no recorded fixture yet.
var Harnesses = []string{"claude-code", "opencode", "codex", "grok"}

// Env locates the harness config directories. Empty fields fall back to the
// documented defaults under Home.
type Env struct {
	Home            string // user home
	ClaudeConfigDir string // CLAUDE_CONFIG_DIR
	XDGConfigHome   string // XDG_CONFIG_HOME
	CodexHome       string // CODEX_HOME
}

// EnvFromOS reads the process environment.
func EnvFromOS() (Env, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Env{}, err
	}
	return Env{
		Home:            home,
		ClaudeConfigDir: os.Getenv("CLAUDE_CONFIG_DIR"),
		XDGConfigHome:   os.Getenv("XDG_CONFIG_HOME"),
		CodexHome:       os.Getenv("CODEX_HOME"),
	}, nil
}

func (e Env) claudeDir() string {
	if e.ClaudeConfigDir != "" {
		return e.ClaudeConfigDir
	}
	return filepath.Join(e.Home, ".claude")
}

func (e Env) opencodeDir() string {
	base := e.XDGConfigHome
	if base == "" {
		base = filepath.Join(e.Home, ".config")
	}
	return filepath.Join(base, "opencode")
}

func (e Env) codexDir() string {
	if e.CodexHome != "" {
		return e.CodexHome
	}
	return filepath.Join(e.Home, ".codex")
}

// ConfigPath is the file agov edits (or, for OpenCode, writes) per harness.
func (e Env) ConfigPath(harness string) (string, error) {
	switch harness {
	case "claude-code":
		return filepath.Join(e.claudeDir(), "settings.json"), nil
	case "opencode":
		// OpenCode 1.19.6 creates opencode.jsonc by itself (seen in the live
		// run after `opencode auth`/`models`); edit that file when it exists.
		jsonc := filepath.Join(e.opencodeDir(), "opencode.jsonc")
		if _, err := os.Stat(jsonc); err == nil {
			return jsonc, nil
		}
		return filepath.Join(e.opencodeDir(), "opencode.json"), nil
	case "codex":
		return filepath.Join(e.codexDir(), "hooks.json"), nil
	case "grok":
		return filepath.Join(e.Home, ".grok", "hooks", "agov.json"), nil
	}
	return "", fmt.Errorf("agov: unknown harness %q", harness)
}

// Installed is one hook registration agov made, kept in state.json.
type Installed struct {
	Harness     string    `json:"harness"`
	ConfigPath  string    `json:"config_path"`
	Fingerprint string    `json:"fingerprint"`
	At          time.Time `json:"installed_at"`
}

// State is ~/.agov/state.json.
type State struct {
	Version   int         `json:"version"`
	Binary    string      `json:"binary"`
	Installed []Installed `json:"installed"`
}

// LoadState reads state.json; a missing file is an empty state.
func LoadState(h Home) (State, error) {
	raw, err := os.ReadFile(h.State())
	if errors.Is(err, os.ErrNotExist) {
		return State{Version: 1}, nil
	}
	if err != nil {
		return State{}, err
	}
	var s State
	if err := json.Unmarshal(raw, &s); err != nil {
		return State{}, fmt.Errorf("state.json: %w", err)
	}
	return s, nil
}

func saveState(h Home, s State) error {
	sort.Slice(s.Installed, func(i, j int) bool { return s.Installed[i].Harness < s.Installed[j].Harness })
	body, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(h.State(), append(body, '\n'), 0o600)
}

// HookCommand is the shell command a harness runs. AGOV_HOME is pinned so
// the hook finds the same state directory whatever the harness's env is.
func HookCommand(bin string, h Home, harness string) string {
	return fmt.Sprintf("%s AGOV_HOME=%s %s hook --harness %s", Marker, shellQuote(h.Root), shellQuote(bin), harness)
}

// Change is what Install or Uninstall did to one harness config.
type Change struct {
	Harness    string `json:"harness"`
	ConfigPath string `json:"config_path"`
	Action     string `json:"action"` // installed, unchanged, removed, absent
}

// Install registers the hook for each harness and records it in state.
// Running it again with the same inputs changes nothing.
func Install(h Home, env Env, bin string, harnesses []string, now time.Time) ([]Change, error) {
	if err := h.Ensure(); err != nil {
		return nil, err
	}
	if !filepath.IsAbs(bin) {
		return nil, fmt.Errorf("agov: binary path %q must be absolute", bin)
	}
	st, err := LoadState(h)
	if err != nil {
		return nil, err
	}
	st.Version, st.Binary = 1, bin
	if err := WriteDefaultPolicy(h); err != nil {
		return nil, err
	}
	if err := ensureKillFile(h); err != nil {
		return nil, err
	}
	var changes []Change
	for _, name := range harnesses {
		path, err := env.ConfigPath(name)
		if err != nil {
			return changes, err
		}
		cmd := HookCommand(bin, h, name)
		changed, err := installOne(h, name, path, cmd)
		if err != nil {
			return changes, fmt.Errorf("%s: %w", name, err)
		}
		fp, err := Fingerprint(name, path)
		if err != nil {
			return changes, err
		}
		action := "unchanged"
		if changed {
			action = "installed"
		}
		changes = append(changes, Change{Harness: name, ConfigPath: path, Action: action})
		st.Installed = upsert(st.Installed, Installed{Harness: name, ConfigPath: path, Fingerprint: fp, At: now.UTC()}, changed)
	}
	return changes, saveState(h, st)
}

// Uninstall removes agov's entries (and only agov's) from each harness the
// state lists, or from the given harnesses. Policy and ledger are kept.
func Uninstall(h Home, env Env, harnesses []string) ([]Change, error) {
	st, err := LoadState(h)
	if err != nil {
		return nil, err
	}
	if len(harnesses) == 0 {
		for _, in := range st.Installed {
			harnesses = append(harnesses, in.Harness)
		}
	}
	var changes []Change
	for _, name := range harnesses {
		path, err := env.ConfigPath(name)
		if err != nil {
			return changes, err
		}
		removed, err := uninstallOne(h, name, path)
		if err != nil {
			return changes, fmt.Errorf("%s: %w", name, err)
		}
		action := "absent"
		if removed {
			action = "removed"
		}
		changes = append(changes, Change{Harness: name, ConfigPath: path, Action: action})
		var keep []Installed
		for _, in := range st.Installed {
			if in.Harness != name {
				keep = append(keep, in)
			}
		}
		st.Installed = keep
	}
	if st.Binary == "" && len(st.Installed) == 0 {
		return changes, nil
	}
	return changes, saveState(h, st)
}

func upsert(list []Installed, item Installed, changed bool) []Installed {
	for i, in := range list {
		if in.Harness == item.Harness {
			if !changed && in.Fingerprint == item.Fingerprint {
				item.At = in.At
			}
			list[i] = item
			return list
		}
	}
	return append(list, item)
}

// OpenCode: the plugin file lives in the agov state directory and
// opencode.json lists it as a file:// plugin. A plugin placed in OpenCode's
// own plugin/ directory makes OpenCode 1.19 npm-install @opencode-ai/plugin
// into the user's config directory on first start (about two minutes, and it
// needs the network); a file:// entry does not.
func installOne(h Home, harness, path, cmd string) (bool, error) {
	switch harness {
	case "opencode":
		if strings.HasSuffix(path, ".jsonc") {
			if raw, err := os.ReadFile(path); err == nil && !json.Valid(raw) {
				// Comments or trailing commas: rewriting would drop them.
				return false, fmt.Errorf("%s has comments; agov does not rewrite it. Add %q to its \"plugin\" list by hand", path, pluginURL(h))
			}
		}
		wrote, err := writeIfDifferent(h.Plugin(), []byte(opencodePlugin(cmd)), 0o644)
		if err != nil {
			return false, err
		}
		edited, err := editJSON(path, func(doc map[string]any) {
			list := withoutAgovPlugin(doc["plugin"])
			doc["plugin"] = append(list, pluginURL(h))
		})
		return wrote || edited, err
	default:
		return editJSON(path, func(doc map[string]any) {
			removeManaged(doc, harness)
			addManaged(doc, harness, cmd)
		})
	}
}

func uninstallOne(h Home, harness, path string) (bool, error) {
	if harness == "opencode" {
		removed := false
		if _, err := os.Stat(path); err == nil {
			edited, err := editJSON(path, func(doc map[string]any) {
				if _, ok := doc["plugin"]; !ok {
					return
				}
				list := withoutAgovPlugin(doc["plugin"])
				if len(list) == 0 {
					delete(doc, "plugin")
				} else {
					doc["plugin"] = list
				}
			})
			if err != nil {
				return false, err
			}
			removed = edited
		}
		if raw, err := os.ReadFile(h.Plugin()); err == nil && bytes.Contains(raw, []byte(Marker)) {
			if err := os.Remove(h.Plugin()); err != nil {
				return removed, err
			}
			removed = true
		}
		return removed, nil
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return editJSON(path, func(doc map[string]any) { removeManaged(doc, harness) })
}

func pluginURL(h Home) string { return "file://" + filepath.ToSlash(h.Plugin()) }

// withoutAgovPlugin drops agov's file:// entry (any state directory) from an
// OpenCode plugin list and keeps every other entry as it was.
func withoutAgovPlugin(v any) []any {
	list, _ := v.([]any)
	var out []any
	for _, item := range list {
		if s, ok := item.(string); ok && strings.HasPrefix(s, "file://") && strings.HasSuffix(s, "/opencode-plugin.js") && strings.Contains(s, "agov") {
			continue
		}
		out = append(out, item)
	}
	return out
}

// hookEvents is which events agov registers per JSON-config harness.
// PreToolUse decides; PostToolUse records the result; SessionStart records
// the session, its process and its model when the harness reports one.
func hookEvents(harness string) []string {
	switch harness {
	case "claude-code":
		return []string{"PreToolUse", "PostToolUse", "SessionStart", "Stop", "SessionEnd"}
	default:
		return []string{"PreToolUse", "PostToolUse"}
	}
}

func addManaged(doc map[string]any, harness, cmd string) {
	hooks, _ := doc["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
		doc["hooks"] = hooks
	}
	for _, event := range hookEvents(harness) {
		entry := map[string]any{"type": "command", "command": cmd, "timeout": hookTimeoutSeconds}
		matcher := map[string]any{"hooks": []any{entry}}
		switch event {
		case "PreToolUse", "PostToolUse":
			matcher["matcher"] = "*"
		}
		if harness == "claude-code" && event == "PreToolUse" {
			// Matcher-level onFailure: Claude Code reads it on the matcher,
			// not on the hook entry (checked against Claude Code 2.1.347).
			matcher["onFailure"] = "block"
		}
		if harness == "grok" && event == "PreToolUse" {
			entry["failClosed"] = true
		}
		list, _ := hooks[event].([]any)
		hooks[event] = append(list, matcher)
	}
}

// hookTimeoutSeconds bounds one hook call. A held call waits for approval
// inside the hook, so this must exceed the hold timeout (default 2m).
const hookTimeoutSeconds = 300

func removeManaged(doc map[string]any, _ string) {
	hooks, _ := doc["hooks"].(map[string]any)
	if hooks == nil {
		return
	}
	for event, raw := range hooks {
		list, ok := raw.([]any)
		if !ok {
			continue
		}
		var keep []any
		for _, m := range list {
			matcher, ok := m.(map[string]any)
			if !ok {
				keep = append(keep, m)
				continue
			}
			inner, _ := matcher["hooks"].([]any)
			var innerKeep []any
			for _, h := range inner {
				if hm, ok := h.(map[string]any); ok {
					if c, _ := hm["command"].(string); strings.Contains(c, Marker) {
						continue
					}
				}
				innerKeep = append(innerKeep, h)
			}
			if len(inner) > 0 && len(innerKeep) == 0 {
				continue
			}
			if len(innerKeep) != len(inner) {
				matcher["hooks"] = innerKeep
			}
			keep = append(keep, matcher)
		}
		if len(keep) == 0 {
			delete(hooks, event)
		} else {
			hooks[event] = keep
		}
	}
	if len(hooks) == 0 {
		delete(doc, "hooks")
	}
}

// editJSON loads a JSON object (missing file = empty), applies fn, and writes
// it back only when the content changed. The first edit of an existing file
// keeps a copy at <path>.agov-backup.
func editJSON(path string, fn func(map[string]any)) (bool, error) {
	raw, err := os.ReadFile(path)
	exists := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	doc := map[string]any{}
	if exists && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &doc); err != nil {
			return false, fmt.Errorf("%s is not a JSON object: %w", path, err)
		}
	}
	before, _ := json.Marshal(doc)
	fn(doc)
	after, _ := json.Marshal(doc)
	if bytes.Equal(before, after) {
		return false, nil
	}
	if exists {
		backup := path + ".agov-backup"
		if _, err := os.Stat(backup); errors.Is(err, os.ErrNotExist) {
			if err := os.WriteFile(backup, raw, 0o600); err != nil {
				return false, err
			}
		}
	}
	body, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return false, err
	}
	return true, writeAtomic(path, append(body, '\n'), 0o600)
}

func writeIfDifferent(path string, body []byte, mode os.FileMode) (bool, error) {
	if raw, err := os.ReadFile(path); err == nil && bytes.Equal(raw, body) {
		return false, nil
	}
	return true, writeAtomic(path, body, mode)
}

func writeAtomic(path string, body []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".agov-tmp"
	if err := os.WriteFile(tmp, body, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Fingerprint hashes agov's own hook entries in a harness config, so a later
// check can tell whether they were removed or edited.
func Fingerprint(harness, path string) (string, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var parts []string
	if harness == "opencode" {
		doc := map[string]any{}
		if json.Unmarshal(raw, &doc) != nil {
			return "", nil
		}
		list, _ := doc["plugin"].([]any)
		for _, item := range list {
			s, _ := item.(string)
			if !strings.HasPrefix(s, "file://") || !strings.HasSuffix(s, "/opencode-plugin.js") {
				continue
			}
			body, err := os.ReadFile(strings.TrimPrefix(s, "file://"))
			if err == nil && bytes.Contains(body, []byte(Marker)) {
				parts = append(parts, s, string(body))
			}
		}
	} else {
		doc := map[string]any{}
		if err := json.Unmarshal(raw, &doc); err != nil {
			return "", nil
		}
		hooks, _ := doc["hooks"].(map[string]any)
		for event, list := range hooks {
			items, _ := list.([]any)
			for _, m := range items {
				matcher, _ := m.(map[string]any)
				inner, _ := matcher["hooks"].([]any)
				for _, h := range inner {
					hm, _ := h.(map[string]any)
					if c, _ := hm["command"].(string); strings.Contains(c, Marker) {
						mj, _ := json.Marshal(matcher)
						parts = append(parts, event+"\x00"+string(mj))
					}
				}
			}
		}
	}
	if len(parts) == 0 {
		return "", nil
	}
	sort.Strings(parts)
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(sum[:]), nil
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// opencodePlugin is the OpenCode plugin agov writes into the global plugin
// directory. OpenCode 1.19 loads {plugin,plugins}/*.{ts,js} from its config
// directory and calls tool.execute.before with {tool, sessionID, callID} and
// {args}; throwing stops the tool. The plugin runs the same agov hook.
func opencodePlugin(cmd string) string {
	return `// ` + Marker + ` — written by agov install; agov uninstall removes it.
import { spawnSync } from "node:child_process";

const CMD = ` + jsString(cmd) + `;

function run(event, input, output, extra) {
  const payload = JSON.stringify({
    hook_event_name: event,
    tool_name: (input && input.tool) || "",
    tool_input: (output && output.args) || {},
    tool_use_id: (input && input.callID) || "",
    session_id: (input && input.sessionID) || "",
    cwd: process.cwd(),
    harness_pid: process.pid,
    ...(extra || {}),
  });
  const res = spawnSync("/bin/sh", ["-c", CMD], { input: payload, encoding: "utf8" });
  if (res.error || res.status !== 0) {
    return { deny: true, reason: "agov hook failed: " + ((res.stderr || (res.error && res.error.message) || "").trim() || "exit " + res.status) };
  }
  let parsed;
  try { parsed = JSON.parse(res.stdout || "{}"); } catch { return { deny: true, reason: "agov hook returned malformed output" }; }
  const s = parsed.hookSpecificOutput || {};
  const decision = s.permissionDecision || parsed.decision || "";
  if (decision === "allow" || event !== "PreToolUse") return { deny: false };
  return { deny: true, reason: s.permissionDecisionReason || parsed.reason || "blocked by agov" };
}

function usage(info) {
  if (!info || info.role !== "assistant" || !info.id) return;
  const t = info.tokens || {};
  run("Usage", { sessionID: info.sessionID }, {}, {
    message_id: info.id, model: (info.providerID ? info.providerID + "/" : "") + (info.modelID || ""),
    cost: Number(info.cost) || 0,
    tokens: { input: t.input || 0, output: t.output || 0, cache: { read: (t.cache && t.cache.read) || 0, write: (t.cache && t.cache.write) || 0 } },
  });
}

export const AgentGovernance = async () => ({
  event: async ({ event }) => {
    if (event && event.type === "message.updated" && event.properties && event.properties.info && event.properties.info.time && event.properties.info.time.completed) {
      usage(event.properties.info);
    }
  },
  "tool.execute.before": async (input, output) => {
    const r = run("PreToolUse", input, output);
    if (r.deny) throw new Error(r.reason);
  },
  "tool.execute.after": async (input, output) => {
    // Only the exit status leaves the harness: tool output is not recorded.
    const md = (output && output.metadata) || {};
    run("PostToolUse", input, output, { tool_response: { metadata: { exit: md.exit, truncated: md.truncated } } });
  },
});
`
}

func jsString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
