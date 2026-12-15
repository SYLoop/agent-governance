package local

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/SYProds/agent-governance/endpoint/agent/enforce"
	"github.com/SYProds/agent-governance/services/policy"
)

func writePolicy(t *testing.T, h Home, s enforce.Snapshot) {
	t.Helper()
	body, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(h.Policy(), body, 0o600); err != nil {
		t.Fatal(err)
	}
}

func mcpRule(pkg string) policy.MCPServerRule { return policy.MCPServerRule{Package: pkg} }

func modelDeny(glob string) *policy.ModelPolicy {
	return &policy.ModelPolicy{Default: policy.EffectAllow, Rules: []policy.ModelRule{{Model: glob, Effect: policy.EffectDeny}}}
}
