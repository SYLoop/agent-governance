package runtime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"

	"github.com/yansigit/agent-governance/contracts/control"
)

// blockFile is what governance-hook reads when GOVERNANCE_KILL_FILE points here.
// Sessions lists harness sessions this process has marked killed.
type blockFile struct {
	Tenant   bool     `json:"tenant"`
	Endpoint bool     `json:"endpoint"`
	Sessions []string `json:"sessions"`
}

func (a *Agent) publishBlock() {
	tenant, endpoint := a.table.Blocked()
	var sessions []string
	for _, s := range a.table.List() {
		if s.State == control.StateKilled {
			sessions = append(sessions, s.ID)
		}
	}
	if sessions == nil {
		sessions = []string{}
	}
	slices.Sort(sessions)
	raw, err := json.Marshal(blockFile{Tenant: tenant, Endpoint: endpoint, Sessions: sessions})
	if err != nil {
		return
	}
	path := filepath.Join(a.cfg.StateDir, "kill-block.json")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, path)
}
