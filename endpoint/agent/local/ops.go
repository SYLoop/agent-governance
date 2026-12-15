package local

import (
	"context"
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

	contract "github.com/SYProds/agent-governance/contracts/inventory"
	"github.com/SYProds/agent-governance/endpoint/agent/enforce"
	"github.com/SYProds/agent-governance/endpoint/agent/inventory"
)

// Detect returns the supported harnesses whose config directory or binary
// exists on this machine.
func Detect(env Env) ([]string, error) {
	rep, err := inventory.Collect(inventory.Options{HomeDir: env.Home}, nil, nil, time.Now())
	if err != nil {
		return nil, err
	}
	found := map[string]bool{}
	for _, in := range rep.Installations {
		found[in.FamilyID] = true
	}
	var out []string
	for _, h := range Harnesses {
		if found[h] {
			out = append(out, h)
		}
	}
	return out, nil
}

// PendingHolds lists holds that have no decision yet.
func PendingHolds(h Home) ([]enforce.Hold, error) {
	dir := filepath.Join(h.Holds(), "pending")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []enforce.Hold
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".json")
		if _, err := os.Stat(filepath.Join(h.Holds(), "decisions", id+".json")); err == nil {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var hd enforce.Hold
		if json.Unmarshal(raw, &hd) == nil {
			out = append(out, hd)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Requested.Before(out[j].Requested) })
	return out, nil
}

// Decide records an approve or deny for a pending hold. The approver is the
// OS account that ran the command. The ledger gets an approval.decide entry
// with the hold id as target, so proposal (enforcement.hold), approval and the
// final decision share one target.
func Decide(h Home, id, decision, approver, note string, now time.Time) error {
	raw, err := os.ReadFile(filepath.Join(h.Holds(), "pending", id+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("no pending hold %q", id)
	}
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(h.Holds(), "decisions", id+".json")); err == nil {
		return fmt.Errorf("hold %q is already decided", id)
	}
	var hd enforce.Hold
	_ = json.Unmarshal(raw, &hd)
	l, err := OpenLedger(h.Ledger())
	if err != nil {
		return err
	}
	defer func() { _ = l.Close() }()
	body, _ := json.Marshal(map[string]any{
		"hold_id": id, "decision": decision, "approver": approver, "note": note,
		"proposal": map[string]any{"harness": hd.Harness, "tool": hd.Tool, "command_class": hd.Class, "command_redacted": hd.Command, "session_id": hd.SessionID},
	})
	// Ledger first: a decision that cannot be recorded is not released.
	if err := l.Append(context.Background(), TenantID, approver, "approval.decide", id, body, now); err != nil {
		return err
	}
	return enforce.FileHolds{Dir: h.Holds()}.Decide(enforce.Approval{Decision: decision, Approver: approver, Note: note}, id)
}

// KillResult reports what agov kill did.
type KillResult struct {
	Scope     string            `json:"scope"`
	Sessions  map[string]string `json:"sessions"`
	BlockFile enforce.BlockFile `json:"block"`
}

// Kill blocks further tool calls (one session, or all when sessionID is
// empty) and then stops the recorded harness processes. The block is
// written first so a harness that survives the signal still cannot run tools.
func Kill(h Home, sessionID, by string, grace time.Duration, now time.Time) (KillResult, error) {
	if err := h.Ensure(); err != nil {
		return KillResult{}, err
	}
	block := readBlock(h)
	res := KillResult{Sessions: map[string]string{}}
	store := SessionStore{Dir: h.Sessions()}
	var targets []Session
	if sessionID == "" {
		res.Scope = "all"
		block.Endpoint = true
		all, err := store.List()
		if err != nil {
			return res, err
		}
		targets = all
	} else {
		res.Scope = "session"
		s, ok, err := store.Get(sessionID)
		if err != nil {
			return res, err
		}
		if !ok {
			s = Session{ID: sessionID}
		}
		targets = []Session{s}
		if !contains(block.Sessions, sessionID) {
			block.Sessions = append(block.Sessions, sessionID)
		}
	}
	if err := writeBlock(h, block); err != nil {
		return res, err
	}
	res.BlockFile = block
	for _, s := range targets {
		if s.PID == 0 {
			res.Sessions[s.ID] = "blocked; no process recorded"
			continue
		}
		how, err := Terminate(s.PID, s.PIDStart, grace)
		if err != nil {
			res.Sessions[s.ID] = "blocked; signal failed: " + err.Error()
			continue
		}
		res.Sessions[s.ID] = fmt.Sprintf("blocked; pid %d %s", s.PID, how)
	}
	l, err := OpenLedger(h.Ledger())
	if err != nil {
		return res, err
	}
	defer func() { _ = l.Close() }()
	body, _ := json.Marshal(res)
	target := sessionID
	if target == "" {
		target = "all"
	}
	return res, l.Append(context.Background(), TenantID, by, "kill.engage", target, body, now)
}

// ClearKill lifts every block.
func ClearKill(h Home, by string, now time.Time) (KillResult, error) {
	res := KillResult{Scope: "clear", Sessions: map[string]string{}}
	if err := writeBlock(h, enforce.BlockFile{Sessions: []string{}}); err != nil {
		return res, err
	}
	res.BlockFile = enforce.BlockFile{Sessions: []string{}}
	l, err := OpenLedger(h.Ledger())
	if err != nil {
		return res, err
	}
	defer func() { _ = l.Close() }()
	return res, l.Append(context.Background(), TenantID, by, "kill.clear", "all", []byte(`{}`), now)
}

func readBlock(h Home) enforce.BlockFile {
	var b enforce.BlockFile
	if raw, err := os.ReadFile(h.Kill()); err == nil {
		_ = json.Unmarshal(raw, &b)
	}
	if b.Sessions == nil {
		b.Sessions = []string{}
	}
	return b
}

func writeBlock(h Home, b enforce.BlockFile) error {
	body, err := json.Marshal(b)
	if err != nil {
		return err
	}
	return writeAtomic(h.Kill(), append(body, '\n'), 0o600)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// HookStatus is one harness's registration state.
type HookStatus struct {
	Harness    string `json:"harness"`
	ConfigPath string `json:"config_path"`
	State      string `json:"state"` // installed, missing, modified
}

// StatusReport is agov status.
type StatusReport struct {
	Hooks        []HookStatus `json:"hooks"`
	Ledger       VerifyResult `json:"ledger"`
	Kill         string       `json:"kill"`
	PendingHolds int          `json:"pending_holds"`
	Gaps         []string     `json:"gaps"`
}

// Status compares each installed hook with what install wrote, verifies
// the ledger, and records any new gap (a removed or edited hook, a broken
// chain) in the ledger. Phase 1 item 8 extends the gap list.
func Status(h Home, env Env, now time.Time) (StatusReport, error) {
	rep := StatusReport{Gaps: []string{}}
	st, err := LoadState(h)
	if err != nil {
		return rep, err
	}
	for _, in := range st.Installed {
		fp, err := Fingerprint(in.Harness, in.ConfigPath)
		if err != nil {
			return rep, err
		}
		hs := HookStatus{Harness: in.Harness, ConfigPath: in.ConfigPath, State: "installed"}
		switch {
		case fp == "":
			hs.State = "missing"
			rep.Gaps = append(rep.Gaps, fmt.Sprintf("hook_missing %s: agov's hook is no longer in %s", in.Harness, in.ConfigPath))
		case fp != in.Fingerprint:
			hs.State = "modified"
			rep.Gaps = append(rep.Gaps, fmt.Sprintf("hook_modified %s: agov's hook entry in %s changed since install", in.Harness, in.ConfigPath))
		}
		rep.Hooks = append(rep.Hooks, hs)
	}
	block := readBlock(h)
	switch {
	case block.Endpoint || block.Tenant:
		rep.Kill = "all tool calls blocked"
	case len(block.Sessions) > 0:
		rep.Kill = fmt.Sprintf("%d session(s) blocked", len(block.Sessions))
	default:
		rep.Kill = "none"
	}
	pending, err := PendingHolds(h)
	if err != nil {
		return rep, err
	}
	rep.PendingHolds = len(pending)
	// Open (or create) the ledger even on a fresh install: a gap found now
	// must be recorded now.
	if err := h.Ensure(); err != nil {
		return rep, err
	}
	l, err := OpenLedger(h.Ledger())
	if err != nil {
		return rep, err
	}
	defer func() { _ = l.Close() }()
	if rep.Ledger, err = l.Verify(context.Background()); err != nil {
		return rep, err
	}
	if !rep.Ledger.OK {
		rep.Gaps = append(rep.Gaps, "ledger_broken: "+rep.Ledger.Problem)
	}
	gaps, err := SessionGaps(h, env, st, l)
	if err != nil {
		return rep, err
	}
	rep.Gaps = append(rep.Gaps, gaps...)
	return rep, recordGaps(h, l, rep.Gaps, now)
}

// SessionGaps finds Claude Code sessions, started after agov was installed
// for Claude Code, whose transcript shows tool calls but whose id never
// reached the ledger: the hook was bypassed (removed, disabled, or another
// config directory). OpenCode session storage is not read yet.
func SessionGaps(h Home, env Env, st State, l *Ledger) ([]string, error) {
	var since time.Time
	for _, in := range st.Installed {
		if in.Harness == "claude-code" {
			since = in.At
		}
	}
	if since.IsZero() {
		return nil, nil
	}
	recs, err := l.Records(context.Background(), "", "")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, r := range recs {
		var body struct {
			SessionID string `json:"session_id"`
			Proposal  struct {
				SessionID string `json:"session_id"`
			} `json:"proposal"`
		}
		if json.Unmarshal([]byte(r.Payload), &body) == nil {
			seen[body.SessionID] = true
			seen[body.Proposal.SessionID] = true
		}
		seen[r.Target] = true
	}
	files, _ := filepath.Glob(filepath.Join(env.claudeDir(), "projects", "*", "*.jsonl"))
	var gaps []string
	for _, f := range files {
		info, err := os.Stat(f)
		if err != nil || info.ModTime().Before(since) {
			continue
		}
		id := strings.TrimSuffix(filepath.Base(f), ".jsonl")
		if seen[id] {
			continue
		}
		n, err := countToolUses(f)
		if err != nil || n == 0 {
			continue
		}
		gaps = append(gaps, fmt.Sprintf("session_unhooked claude-code %s: %d tool calls in the transcript, none in the ledger", id, n))
	}
	sort.Strings(gaps)
	return gaps, nil
}

func countToolUses(path string) (int, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.Contains(line, `"tool_use"`) || !strings.Contains(line, `"assistant"`) {
			continue
		}
		var rec struct {
			Type    string `json:"type"`
			Message struct {
				Content []struct {
					Type string `json:"type"`
				} `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal([]byte(line), &rec) != nil || rec.Type != "assistant" {
			continue
		}
		for _, c := range rec.Message.Content {
			if c.Type == "tool_use" {
				n++
			}
		}
	}
	return n, nil
}

// recordGaps appends each gap once (keyed by its text) so repeated status
// calls do not flood the ledger.
func recordGaps(h Home, l *Ledger, gaps []string, now time.Time) error {
	if len(gaps) == 0 {
		return nil
	}
	path := filepath.Join(h.Root, "gaps-recorded.json")
	seen := map[string]bool{}
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &seen)
	}
	changed := false
	for _, g := range gaps {
		if seen[g] {
			continue
		}
		kind := g
		if i := strings.IndexAny(g, " :"); i > 0 {
			kind = g[:i]
		}
		body, _ := json.Marshal(map[string]string{"gap": g})
		if err := l.Append(context.Background(), TenantID, "agov-status", "gap."+kind, "endpoint", body, now); err != nil {
			return err
		}
		seen[g] = true
		changed = true
	}
	if !changed {
		return nil
	}
	body, _ := json.Marshal(seen)
	return writeAtomic(path, body, 0o600)
}

// InventoryReport is agov inventory: the scan plus what changed since the
// last scan on this machine.
type InventoryReport struct {
	contract.Report
	ConfigChanges []ConfigChange `json:"config_changes"`
}

// ConfigChange is an MCP server that appeared, disappeared, or whose config
// hash changed since the previous agov inventory.
type ConfigChange struct {
	Kind       string `json:"kind"` // added, removed, changed
	FamilyID   string `json:"family_id"`
	Name       string `json:"name"`
	ConfigPath string `json:"config_path"`
	Previous   string `json:"previous_hash,omitempty"`
	Current    string `json:"current_hash,omitempty"`
}

// ServerConfigHash hashes the identity fields of a configured server
// (transport, sanitized command or URL, disabled flag). Env values and
// headers are not in the inventory, so they are not in the hash.
func ServerConfigHash(s contract.MCPServer) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{s.Transport, s.CommandOrURL, fmt.Sprint(s.Disabled)}, "\x00")))
	return hex.EncodeToString(sum[:])
}

// Inventory scans the machine, compares MCP server config hashes with the
// previous scan, records changes in the ledger, and saves the new snapshot.
// Tool-list changes come from the hook (tool names seen per server); this
// scan does not start MCP servers to list their tools.
func Inventory(h Home, env Env, projects []string, now time.Time) (InventoryReport, error) {
	if err := h.Ensure(); err != nil {
		return InventoryReport{}, err
	}
	store, err := inventory.OpenFileStore(filepath.Join(h.Root, "sightings.json"))
	if err != nil {
		return InventoryReport{}, err
	}
	rep, err := inventory.Collect(inventory.Options{HomeDir: env.Home, ProjectDirs: projects}, store, nil, now)
	if err != nil {
		return InventoryReport{}, err
	}
	out := InventoryReport{Report: rep, ConfigChanges: []ConfigChange{}}
	key := func(s contract.MCPServer) string {
		return s.FamilyID + "\x00" + s.Name + "\x00" + s.ConfigPath + "\x00" + s.ProjectPath
	}
	snapPath := filepath.Join(h.Root, "inventory.json")
	prev := map[string]contract.MCPServer{}
	first := true
	if raw, err := os.ReadFile(snapPath); err == nil {
		first = false
		var list []contract.MCPServer
		if json.Unmarshal(raw, &list) == nil {
			for _, s := range list {
				prev[key(s)] = s
			}
		}
	}
	cur := map[string]contract.MCPServer{}
	for _, s := range rep.MCPServers {
		cur[key(s)] = s
		p, ok := prev[key(s)]
		switch {
		case !ok && !first:
			out.ConfigChanges = append(out.ConfigChanges, ConfigChange{Kind: "added", FamilyID: s.FamilyID, Name: s.Name, ConfigPath: s.ConfigPath, Current: ServerConfigHash(s)})
		case ok && ServerConfigHash(p) != ServerConfigHash(s):
			out.ConfigChanges = append(out.ConfigChanges, ConfigChange{Kind: "changed", FamilyID: s.FamilyID, Name: s.Name, ConfigPath: s.ConfigPath, Previous: ServerConfigHash(p), Current: ServerConfigHash(s)})
		}
	}
	for k, p := range prev {
		if _, ok := cur[k]; !ok {
			out.ConfigChanges = append(out.ConfigChanges, ConfigChange{Kind: "removed", FamilyID: p.FamilyID, Name: p.Name, ConfigPath: p.ConfigPath, Previous: ServerConfigHash(p)})
		}
	}
	sort.Slice(out.ConfigChanges, func(i, j int) bool {
		a, b := out.ConfigChanges[i], out.ConfigChanges[j]
		return a.FamilyID+a.Name+a.Kind < b.FamilyID+b.Name+b.Kind
	})
	l, err := OpenLedger(h.Ledger())
	if err != nil {
		return out, err
	}
	defer func() { _ = l.Close() }()
	summary, _ := json.Marshal(map[string]any{
		"installations": len(rep.Installations), "mcp_servers": len(rep.MCPServers),
		"findings": rep.Findings, "config_changes": out.ConfigChanges,
	})
	if err := l.Append(context.Background(), TenantID, "agov-inventory", "inventory.scan", "endpoint", summary, now); err != nil {
		return out, err
	}
	snap, _ := json.Marshal(rep.MCPServers)
	return out, writeAtomic(snapPath, snap, 0o600)
}
