package enforce

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/yansigit/agent-governance/services/policy"
)

// Snapshot is the policy version pushed to an endpoint.
// Document is the immutable version the engine evaluates. BudgetRules on
// the document are ignored here; spend decisions come from BudgetDecider.
type Snapshot struct {
	PolicyID string          `json:"policy_id"`
	Version  int             `json:"version"`
	Document policy.Document `json:"document"`
}

// PolicySource loads the version the hook must evaluate.
type PolicySource interface {
	Load() (Snapshot, error)
}

// FilePolicy reads a snapshot from disk.
type FilePolicy struct {
	Path string
}

// Load reads and validates the snapshot.
func (f FilePolicy) Load() (Snapshot, error) {
	body, err := os.ReadFile(f.Path)
	if err != nil {
		return Snapshot{}, err
	}
	var snap Snapshot
	if err := json.Unmarshal(body, &snap); err != nil {
		return Snapshot{}, fmt.Errorf("policy snapshot: %w", err)
	}
	if snap.PolicyID == "" || snap.Version < 1 {
		return Snapshot{}, fmt.Errorf("policy snapshot: policy_id and version are required")
	}
	if err := policy.Validate(snap.Document); err != nil {
		return Snapshot{}, fmt.Errorf("policy snapshot: %w", err)
	}
	return snap, nil
}
