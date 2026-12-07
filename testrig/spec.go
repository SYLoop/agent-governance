package testrig

import "github.com/yansigit/agent-governance/contracts/harness"

// Spec is one harness the rig knows how to install, detect, and drive.
// Gemini CLI is not a spec.
type Spec struct {
	ID            string
	DisplayName   string
	Binaries      []string
	VersionArgs   []string
	NPMPackage    string
	InstallURL    string
	CredentialEnv []string
}

// Specs returns the five MVP harnesses in contracts/harness order.
func Specs() []Spec {
	byID := map[string]Spec{
		"claude-code": {
			ID: "claude-code", DisplayName: "Claude Code",
			Binaries: []string{"claude"}, VersionArgs: []string{"--version"},
			NPMPackage:    "@anthropic-ai/claude-code",
			CredentialEnv: []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"},
		},
		"opencode": {
			ID: "opencode", DisplayName: "OpenCode",
			Binaries: []string{"opencode"}, VersionArgs: []string{"--version"},
			NPMPackage: "@opencode/cli",
			CredentialEnv: []string{
				"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "OPENROUTER_API_KEY",
				"GEMINI_API_KEY", "GOOGLE_GENERATIVE_AI_API_KEY", "XAI_API_KEY",
			},
		},
		"codex": {
			ID: "codex", DisplayName: "Codex",
			Binaries: []string{"codex"}, VersionArgs: []string{"--version"},
			NPMPackage:    "@openai/codex",
			CredentialEnv: []string{"CODEX_API_KEY"},
		},
		"grok": {
			ID: "grok", DisplayName: "Grok Build TUI",
			Binaries: []string{"grok", "cursor-agent", "cursor"}, VersionArgs: []string{"--version"},
			InstallURL:    "https://x.ai/cli/unified/install.sh",
			CredentialEnv: []string{"XAI_API_KEY"},
		},
		"agy": {
			ID: "agy", DisplayName: "Antigravity",
			Binaries: []string{"agy"}, VersionArgs: []string{"--version"},
			InstallURL:    "https://antigravity.google/cli/install.sh",
			CredentialEnv: []string{"GEMINI_API_KEY"},
		},
	}
	out := make([]Spec, 0, len(byID))
	for _, family := range harness.All() {
		spec, ok := byID[family.ID]
		if !ok {
			continue
		}
		spec.DisplayName = family.DisplayName
		out = append(out, spec)
	}
	return out
}

// LiveArgv is the non-interactive argv after the binary. The prompt does not
// use a leading dash, so it is not parsed as a flag.
//
// Claude Code must not be started with --bare: bare mode skips project hooks.
// Codex exec reads CODEX_API_KEY and does not read OPENAI_API_KEY.
// Grok's one-shot flag is --single. Antigravity's is --print with the prompt
// attached, because a following token is consumed as the prompt.
func (s Spec) LiveArgv(prompt string) []string {
	switch s.ID {
	case "claude-code":
		return []string{"-p", prompt, "--allowedTools", "Bash", "--output-format", "json"}
	case "opencode":
		return []string{"run", prompt}
	case "codex":
		return []string{"exec", "--skip-git-repo-check", prompt}
	case "grok":
		return []string{"--single=" + prompt}
	case "agy":
		return []string{"--print=" + prompt}
	default:
		return nil
	}
}
