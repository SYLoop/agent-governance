package local

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	contract "github.com/SYProds/agent-governance/contracts/inventory"
	"github.com/SYProds/agent-governance/endpoint/agent/enforce"
	"github.com/SYProds/agent-governance/endpoint/agent/inventory"
)

// HookInput is the part of a harness payload the local pack reads beyond
// what enforce.Parse extracts.
type HookInput struct {
	Event        string          `json:"hook_event_name"`
	SessionID    string          `json:"session_id"`
	ToolUseID    string          `json:"tool_use_id"`
	ToolName     string          `json:"tool_name"`
	Model        any             `json:"model"`
	CWD          string          `json:"cwd"`
	Source       string          `json:"source"`
	HarnessPID   int             `json:"harness_pid"`
	ToolResponse json.RawMessage `json:"tool_response"`
	Transcript   string          `json:"transcript_path"`
	// OpenCode usage events (sent by the agov plugin on message.updated).
	MessageID string  `json:"message_id"`
	CostUSD   float64 `json:"cost"`
	Tokens    struct {
		Input  int64 `json:"input"`
		Output int64 `json:"output"`
		Cache  struct {
			Read  int64 `json:"read"`
			Write int64 `json:"write"`
		} `json:"cache"`
	} `json:"tokens"`
}

// Hook runs one harness hook call against the local state directory.
type Hook struct {
	Home     Home
	Harness  string
	Env      Env
	PID      int // the hook process's parent; 0 means os.Getppid()
	Now      func() time.Time
	Timeout  time.Duration // hold timeout; 0 means 2m
	Approver string        // unused by the hook; set by approve
}

// Run handles one payload and returns the bytes to print on stdout. It never
// returns an error for a PreToolUse call: any failure is rendered as deny.
func (k *Hook) Run(ctx context.Context, raw []byte) []byte {
	now := k.now()
	var in HookInput
	_ = json.Unmarshal(bytes.TrimSpace(raw), &in)
	k.ingestUsage(ctx, in, now)
	switch in.Event {
	case "Usage", "Stop", "SessionEnd":
		// Spend was ingested above; nothing to decide.
		return []byte("{}")
	case "SessionStart":
		k.sessionStart(ctx, in, now)
		return []byte("{}")
	case "PostToolUse", "tool.execute.after":
		k.postToolUse(ctx, in, now)
		return []byte("{}")
	}
	return k.preToolUse(ctx, raw, in, now)
}

func (k *Hook) preToolUse(ctx context.Context, raw []byte, in HookInput, now time.Time) []byte {
	deny := func(reason string) []byte {
		body, _ := enforce.Render(k.Harness, "PreToolUse", "deny", reason)
		return body
	}
	proposal, err := enforce.Parse(raw)
	if err != nil {
		return deny("agov: hook payload was rejected")
	}
	proposal.Family = k.Harness
	if proposal.Model == "" {
		proposal.Model = modelString(in.Model)
	}
	ledger, err := OpenLedger(k.Home.Ledger())
	if err != nil {
		return deny("agov: ledger could not be opened")
	}
	defer func() { _ = ledger.Close() }()
	sessions := SessionStore{Dir: k.Home.Sessions()}
	if proposal.SessionID != "" {
		k.touchSession(sessions, in, proposal.SessionID, now, true)
	}
	pol := enforce.FilePolicy{Path: k.Home.Policy()}
	engine := &enforce.Engine{
		Policy: pol,
		Holds:  enforce.FileHolds{Dir: k.Home.Holds()},
		Kill:   enforce.FileKill{Path: k.Home.Kill()},
		Checks: []enforce.Check{
			&MCPCheck{
				Policy:    pol,
				Inventory: k.inventory(proposal.CWD),
				Seen:      &ToolNames{Path: filepath.Join(k.Home.Root, "mcp-tools.json")},
				Ledger:    ledger,
				Harness:   k.Harness,
				Now:       k.Now,
			},
			&ModelCheck{Policy: pol, Sessions: sessions, Harness: k.Harness},
			&SQLCheck{Policy: pol, Raw: raw},
			&SpendCheck{Home: k.Home, Harness: k.Harness, Ledger: ledger, Now: k.Now},
		},
		Audit:    ledger,
		TenantID: TenantID,
		Actor:    "agov-hook:" + k.Harness,
		Timeout:  k.Timeout,
		Now:      k.Now,
	}
	out, _ := engine.Enforce(ctx, proposal)
	final := out.Final
	if final != "allow" {
		final = "deny"
	}
	reason := out.Reason
	if final == "deny" && reason == "" {
		reason = "denied"
	}
	if final == "deny" {
		reason = "agov: " + reason
	}
	body, err := enforce.Render(k.Harness, "PreToolUse", final, reason)
	if err != nil {
		return deny("agov: decision could not be rendered")
	}
	return body
}

// ingestUsage records what the harness reports about spend: Claude Code's
// transcript cost-state, or an OpenCode usage event. Errors are ignored: a
// spend read failure must not block a tool call (the budget check then sees
// the last stored value).
func (k *Hook) ingestUsage(ctx context.Context, in HookInput, now time.Time) {
	var u Usage
	switch {
	case k.Harness == "claude-code" && in.Transcript != "":
		got, ok, err := ClaudeTranscriptUsage(in.Transcript)
		if err != nil || !ok {
			return
		}
		u = got
	case in.Event == "Usage" && in.MessageID != "":
		u = Usage{
			Key: k.Harness + ":" + in.MessageID, SessionID: in.SessionID, Harness: k.Harness, Model: modelString(in.Model),
			InputTokens: in.Tokens.Input, OutputTokens: in.Tokens.Output, CacheRead: in.Tokens.Cache.Read, CacheWrite: in.Tokens.Cache.Write,
			CostUSD: in.CostUSD, Source: k.Harness + " message cost (harness estimate)",
		}
	default:
		return
	}
	u.At = now
	if err := k.Home.Ensure(); err != nil {
		return
	}
	sp, err := OpenSpend(k.Home.Ledger())
	if err != nil {
		return
	}
	defer func() { _ = sp.Close() }()
	_ = sp.Record(ctx, u)
}

func (k *Hook) sessionStart(ctx context.Context, in HookInput, now time.Time) {
	if in.SessionID == "" {
		return
	}
	s := k.touchSession(SessionStore{Dir: k.Home.Sessions()}, in, in.SessionID, now, false)
	ledger, err := OpenLedger(k.Home.Ledger())
	if err != nil {
		return
	}
	defer func() { _ = ledger.Close() }()
	body, _ := json.Marshal(map[string]any{
		"harness": k.Harness, "session_id": in.SessionID, "source": in.Source,
		"model": s.Model, "pid": s.PID, "cwd": in.CWD,
	})
	_ = ledger.Append(ctx, TenantID, "agov-hook:"+k.Harness, "session.start", in.SessionID, body, now)
	_ = ledger.Close()
	// Each new session re-checks for bypass (a removed or edited hook on
	// another harness, unhooked sessions, a broken chain) and records new gaps.
	if k.Env.Home != "" {
		_, _ = Status(k.Home, k.Env, now)
	}
}

func (k *Hook) postToolUse(ctx context.Context, in HookInput, now time.Time) {
	ledger, err := OpenLedger(k.Home.Ledger())
	if err != nil {
		return
	}
	defer func() { _ = ledger.Close() }()
	target := in.ToolUseID
	if target == "" {
		target = in.SessionID
	}
	body, _ := json.Marshal(map[string]any{
		"harness": k.Harness, "session_id": in.SessionID, "tool_use_id": in.ToolUseID,
		"tool": in.ToolName, "outcome": summarizeResponse(in.ToolResponse),
	})
	_ = ledger.Append(ctx, TenantID, "agov-hook:"+k.Harness, "enforcement.result", target, body, now)
}

// summarizeResponse keeps only whether the tool succeeded and how much it
// returned; tool output is not recorded.
func summarizeResponse(raw json.RawMessage) map[string]any {
	out := map[string]any{"bytes": len(raw)}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return out
	}
	for _, key := range []string{"exit_code", "exitCode", "interrupted", "is_error", "isError", "success"} {
		if v, ok := m[key]; ok {
			out[key] = v
		}
	}
	if md, ok := m["metadata"].(map[string]any); ok {
		for _, key := range []string{"exit", "exitCode"} {
			if v, ok := md[key]; ok {
				out["exit_code"] = v
			}
		}
	}
	return out
}

func (k *Hook) touchSession(store SessionStore, in HookInput, id string, now time.Time, toolCall bool) Session {
	s, _ := store.Update(id, func(s *Session) {
		if s.StartedAt.IsZero() {
			s.StartedAt = now.UTC()
		}
		s.LastSeen = now.UTC()
		s.Harness = k.Harness
		if in.CWD != "" {
			s.CWD = in.CWD
		}
		if m := modelString(in.Model); m != "" {
			s.Model = m
		}
		if toolCall {
			s.ToolCalls++
		}
		if s.PID == 0 {
			if in.HarnessPID > 0 {
				s.PID = in.HarnessPID
				_, _, s.PIDStart, _ = procStat(in.HarnessPID)
			} else {
				ppid := k.PID
				if ppid == 0 {
					ppid = os.Getppid()
				}
				s.PID, s.PIDStart = HarnessProcess(ppid)
			}
		}
	})
	return s
}

func (k *Hook) inventory(cwd string) func() (contract.Report, error) {
	return func() (contract.Report, error) {
		home := k.Env.Home
		if home == "" {
			home, _ = os.UserHomeDir()
		}
		var projects []string
		if cwd != "" {
			projects = []string{cwd}
		}
		return inventory.Collect(inventory.Options{HomeDir: home, ProjectDirs: projects, BinDirs: []string{}}, nil, nil, k.now())
	}
}

func (k *Hook) now() time.Time {
	if k.Now != nil {
		return k.Now()
	}
	return time.Now()
}

// modelString accepts Claude Code's model field, which may be a string or an
// object with an id or display_name.
func modelString(v any) string {
	switch m := v.(type) {
	case string:
		return m
	case map[string]any:
		for _, key := range []string{"id", "model", "display_name"} {
			if s, ok := m[key].(string); ok && s != "" {
				return s
			}
		}
	}
	return ""
}
