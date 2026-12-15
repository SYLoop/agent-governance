package local

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	contract "github.com/SYProds/agent-governance/contracts/inventory"
)

// Session is what agov knows about one harness session.
type Session struct {
	ID        string    `json:"session_id"`
	Harness   string    `json:"harness"`
	PID       int       `json:"pid,omitempty"`
	PIDStart  string    `json:"pid_start,omitempty"`
	Model     string    `json:"model,omitempty"`
	CWD       string    `json:"cwd,omitempty"`
	StartedAt time.Time `json:"started_at"`
	LastSeen  time.Time `json:"last_seen"`
	ToolCalls int       `json:"tool_calls"`
}

// SessionStore keeps one JSON file per session under ~/.agov/sessions.
type SessionStore struct {
	Dir string
}

func (s SessionStore) path(id string) string {
	sum := sha256.Sum256([]byte(id))
	return filepath.Join(s.Dir, hex.EncodeToString(sum[:8])+".json")
}

// Get reads one session.
func (s SessionStore) Get(id string) (Session, bool, error) {
	raw, err := os.ReadFile(s.path(id))
	if errors.Is(err, os.ErrNotExist) {
		return Session{}, false, nil
	}
	if err != nil {
		return Session{}, false, err
	}
	var out Session
	if err := json.Unmarshal(raw, &out); err != nil {
		return Session{}, false, err
	}
	return out, true, nil
}

// Update applies fn to the session (creating it) and saves it.
func (s SessionStore) Update(id string, fn func(*Session)) (Session, error) {
	cur, ok, err := s.Get(id)
	if err != nil {
		return Session{}, err
	}
	if !ok {
		cur = Session{ID: id}
	}
	fn(&cur)
	body, err := json.MarshalIndent(cur, "", "  ")
	if err != nil {
		return Session{}, err
	}
	return cur, writeAtomic(s.path(id), append(body, '\n'), 0o600)
}

// List returns every session, newest first.
func (s SessionStore) List() ([]Session, error) {
	entries, err := os.ReadDir(s.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Session
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(s.Dir, e.Name()))
		if err != nil {
			continue
		}
		var one Session
		if json.Unmarshal(raw, &one) == nil && one.ID != "" {
			out = append(out, one)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastSeen.After(out[j].LastSeen) })
	return out, nil
}

// ToolNames remembers which tool names each MCP server has exposed in hook
// payloads. The hash is HashTools over names only, so it is not comparable
// with a hash of the server's full tool list.
type ToolNames struct {
	Path string
	mu   sync.Mutex
}

type toolNameEntry struct {
	Tools     []string `json:"tools"`
	FirstSeen string   `json:"first_seen"`
}

// Observe records tool on server. changed is true when the server was seen
// before and this tool name is new.
func (t *ToolNames) Observe(server contract.MCPServer, tool string, now time.Time) (hash string, changed bool, prev string, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	all := map[string]toolNameEntry{}
	if raw, err := os.ReadFile(t.Path); err == nil {
		_ = json.Unmarshal(raw, &all)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", false, "", err
	}
	key := server.FamilyID + "\x00" + server.Name + "\x00" + server.CommandOrURL
	cur, seen := all[key]
	prev = namesHash(cur.Tools)
	for _, name := range cur.Tools {
		if name == tool {
			return prev, false, prev, nil
		}
	}
	if !seen {
		cur.FirstSeen = now.UTC().Format(time.RFC3339)
	}
	cur.Tools = append(cur.Tools, tool)
	sort.Strings(cur.Tools)
	all[key] = cur
	body, err := json.Marshal(all)
	if err != nil {
		return "", false, "", err
	}
	if err := writeAtomic(t.Path, body, 0o600); err != nil {
		return "", false, "", err
	}
	return namesHash(cur.Tools), seen, prev, nil
}

func namesHash(names []string) string {
	if len(names) == 0 {
		return ""
	}
	tools := make([]contract.Tool, 0, len(names))
	for _, n := range names {
		tools = append(tools, contract.Tool{Name: n})
	}
	h, _ := contract.HashTools(tools)
	return h
}
