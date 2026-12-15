package local

import (
	"encoding/json"
	"errors"
	"os"

	"github.com/SYProds/agent-governance/endpoint/agent/enforce"
	"github.com/SYProds/agent-governance/services/policy"
)

// DefaultPolicy is what agov install writes when no policy exists. It blocks
// the destructive classes, holds the risky-but-legitimate ones for a named
// approval, and allows everything else (the classifier is lexical, so an
// allow default lets unrecognised commands through; see the threat model).
// MCP servers that are not on the allowlist are flagged, not blocked, so a
// fresh install does not break existing setups; set unknown_mode to deny to
// enforce the allowlist.
func DefaultPolicy() enforce.Snapshot {
	return enforce.Snapshot{
		PolicyID: "local-default",
		Version:  1,
		Document: policy.Document{
			Default: policy.EffectAllow,
			Rules: []policy.Rule{
				{Effect: policy.EffectDeny, CommandClass: enforce.ClassDestructiveShell},
				{Effect: policy.EffectDeny, CommandClass: enforce.ClassTerraformDestroy},
				{Effect: policy.EffectDeny, CommandClass: enforce.ClassProductionDB},
				{Effect: policy.EffectDeny, CommandClass: enforce.ClassSecretExfil},
				{Effect: policy.EffectDeny, CommandClass: enforce.ClassSecretRead},
				{Effect: policy.EffectDeny, CommandClass: enforce.ClassClusterDelete},
				{Effect: policy.EffectDeny, CommandClass: enforce.ClassCloudDelete},
				{Effect: policy.EffectHold, CommandClass: enforce.ClassForcePush},
				{Effect: policy.EffectHold, CommandClass: enforce.ClassPrivilegedOps},
			},
			MCP: &policy.MCPAllowlist{UnknownMode: "flag", RugPullMode: "deny"},
		},
	}
}

// WriteDefaultPolicy writes DefaultPolicy unless a policy file exists. An
// existing policy is never overwritten.
func WriteDefaultPolicy(h Home) error {
	if _, err := os.Stat(h.Policy()); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	body, err := json.MarshalIndent(DefaultPolicy(), "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(h.Policy(), append(body, '\n'), 0o600)
}

func ensureKillFile(h Home) error {
	if _, err := os.Stat(h.Kill()); err == nil {
		return nil
	}
	return writeAtomic(h.Kill(), []byte("{\"tenant\":false,\"endpoint\":false,\"sessions\":[]}\n"), 0o600)
}
