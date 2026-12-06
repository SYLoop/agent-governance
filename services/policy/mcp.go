package policy

import (
	"fmt"
	"net/url"
	"path"
	"strings"
	"unicode"

	"github.com/yansigit/agent-governance/contracts/inventory"
)

const (
	// DecisionAllowed is an MCP server that matched an allowlist entry and
	// whose observed tool list still matches the pin, when a pin is set.
	DecisionAllowed = "allowed"
	// DecisionFlagged is recorded for the console and does not by itself
	// mean the server was blocked. Enforcement chooses what flagged does.
	DecisionFlagged = "flagged"
	// DecisionBlocked is the fail-closed result of unknown_mode or
	// rug_pull_mode deny.
	DecisionBlocked = "blocked"
	// DecisionUnset means this policy version has no MCP section. It is not
	// an allow. Enforcement must not treat it as allowed.
	DecisionUnset = "unset"

	// ReasonAllow is an identity match with no rug pull.
	ReasonAllow = "allow"
	// ReasonUnknown is a server that matched no allowlist entry.
	ReasonUnknown = "unknown"
	// ReasonRugPull is a pinned hash mismatch or a toolset_change finding
	// on an allowlisted server whose current hash is not the pin.
	ReasonRugPull = "rug_pull"
	// ReasonHashUnobserved is a pinned server with no tool list yet. It is
	// flagged, not blocked, so the endpoint can still list tools. The next
	// observation is a rug pull when the hash differs.
	ReasonHashUnobserved = "hash_unobserved"
	// ReasonNotConfigured means the policy version has no mcp section.
	ReasonNotConfigured = "not_configured"
)

// MCPAllowlist is the per-policy MCP server allowlist.
// UnknownMode and RugPullMode are flag or deny. Empty means deny, so a
// present allowlist fails closed. deny and block both produce a blocked
// decision. flag and flagged both produce a flagged decision.
type MCPAllowlist struct {
	UnknownMode string          `json:"unknown_mode,omitempty"`
	RugPullMode string          `json:"rug_pull_mode,omitempty"`
	Servers     []MCPServerRule `json:"servers,omitempty"`
}

// MCPServerRule identifies one allowed server.
// Command matches a stdio command_or_url. URL matches an http command_or_url.
// Package matches the package token parsed from a stdio command. At least
// one of those three is required. Patterns use the same globs as path rules:
// * stays inside one slash-separated segment, ** crosses segments. A pattern
// of * therefore does not match a command that contains a slash.
type MCPServerRule struct {
	Command     string `json:"command,omitempty"`
	URL         string `json:"url,omitempty"`
	Package     string `json:"package,omitempty"`
	Name        string `json:"name,omitempty"`
	Transport   string `json:"transport,omitempty"`
	ToolsetHash string `json:"toolset_hash,omitempty"`
}

// MCPDecision is one server's result. RuleIndex is -1 when no entry matched
// or the section is absent. CommandOrURL is the redacted identity: URL
// userinfo, query, and fragment are removed before the decision is returned
// or audited.
type MCPDecision struct {
	Effect       string `json:"effect"`
	Reason       string `json:"reason"`
	RuleIndex    int    `json:"rule_index"`
	FamilyID     string `json:"family_id,omitempty"`
	Name         string `json:"name,omitempty"`
	Transport    string `json:"transport,omitempty"`
	CommandOrURL string `json:"command_or_url,omitempty"`
	ObservedHash string `json:"observed_hash,omitempty"`
	PinnedHash   string `json:"pinned_hash,omitempty"`
	Disabled     bool   `json:"disabled,omitempty"`
	FindingKind  string `json:"finding_kind,omitempty"`
}

// MCPEvaluation is the batch EvaluateMCP returns.
// Configured is false when the document has no mcp section.
type MCPEvaluation struct {
	Configured bool          `json:"configured"`
	Decisions  []MCPDecision `json:"decisions"`
}

// EvaluateMCP decides each server. findings are inventory findings; a
// toolset_change whose identity matches the server is a rug pull unless the
// matched entry's pin equals the current hash. The most specific matching
// entry wins. Equal specificity prefers an entry whose pin equals the
// observed hash, then the earlier entry.
func EvaluateMCP(doc Document, servers []inventory.MCPServer, findings []inventory.Finding) (MCPEvaluation, error) {
	if doc.MCP == nil {
		decisions := make([]MCPDecision, 0, len(servers))
		redactedFindings := redactFindings(findings)
		for _, server := range servers {
			server = redactServer(server)
			decision := baseDecision(server)
			decision.Effect = DecisionUnset
			decision.Reason = ReasonNotConfigured
			decision.RuleIndex = -1
			if finding, ok := matchingFinding(server, redactedFindings); ok {
				decision.FindingKind = finding.Kind
			}
			decisions = append(decisions, decision)
		}
		return MCPEvaluation{Configured: false, Decisions: decisions}, nil
	}
	if err := validateMCP(doc.MCP); err != nil {
		return MCPEvaluation{}, err
	}
	redactedFindings := redactFindings(findings)
	decisions := make([]MCPDecision, 0, len(servers))
	for _, server := range servers {
		decision, err := decideServer(*doc.MCP, redactServer(server), redactedFindings)
		if err != nil {
			return MCPEvaluation{}, err
		}
		decisions = append(decisions, decision)
	}
	return MCPEvaluation{Configured: true, Decisions: decisions}, nil
}

func validateMCP(list *MCPAllowlist) error {
	if list == nil {
		return nil
	}
	if _, err := canonicalMode(list.UnknownMode); err != nil {
		return err
	}
	if _, err := canonicalMode(list.RugPullMode); err != nil {
		return err
	}
	for _, rule := range list.Servers {
		if err := validateServerRule(rule); err != nil {
			return err
		}
	}
	return nil
}

func validateServerRule(rule MCPServerRule) error {
	if rule.Command == "" && rule.URL == "" && rule.Package == "" {
		return fmt.Errorf("%w: mcp identity", ErrInvalid)
	}
	if rule.Command != "" && rule.URL != "" {
		return fmt.Errorf("%w: mcp command and url", ErrInvalid)
	}
	if rule.Transport != "" && rule.Transport != inventory.TransportStdio && rule.Transport != inventory.TransportHTTP {
		return fmt.Errorf("%w: mcp transport", ErrInvalid)
	}
	for _, pattern := range []string{rule.Command, rule.URL, rule.Package, rule.Name} {
		if pattern == "" {
			continue
		}
		if _, err := globMatch(pattern, "x"); err != nil {
			return err
		}
	}
	if rule.URL != "" {
		if err := rejectSecretURL(rule.URL); err != nil {
			return err
		}
	}
	if rule.ToolsetHash != "" && !hashRe.MatchString(rule.ToolsetHash) {
		return fmt.Errorf("%w: toolset hash", ErrInvalid)
	}
	return nil
}

func decideServer(list MCPAllowlist, server inventory.MCPServer, findings []inventory.Finding) (MCPDecision, error) {
	decision := baseDecision(server)
	decision.RuleIndex = -1
	finding, hasFinding := matchingFinding(server, findings)
	if hasFinding {
		decision.FindingKind = finding.Kind
	}
	observed := normHash(server.ToolsetHash)
	if observed == "" && hasFinding {
		observed = normHash(finding.CurrentHash)
	}
	decision.ObservedHash = observed

	rule, idx, ok, err := selectRule(list.Servers, server, observed)
	if err != nil {
		return MCPDecision{}, err
	}
	if !ok {
		effect, err := effectForMode(list.UnknownMode)
		if err != nil {
			return MCPDecision{}, err
		}
		decision.Effect = effect
		decision.Reason = ReasonUnknown
		return decision, nil
	}
	decision.RuleIndex = idx
	pin := normHash(rule.ToolsetHash)
	decision.PinnedHash = pin
	if pin != "" && observed != "" && pin != observed {
		return rugPull(decision, list.RugPullMode)
	}
	if pin != "" && observed == "" {
		decision.Effect = DecisionFlagged
		decision.Reason = ReasonHashUnobserved
		return decision, nil
	}
	if hasFinding && finding.Kind == inventory.FindingToolsetChange && (pin == "" || observed == "" || pin != observed) {
		return rugPull(decision, list.RugPullMode)
	}
	decision.Effect = DecisionAllowed
	decision.Reason = ReasonAllow
	return decision, nil
}

func rugPull(decision MCPDecision, mode string) (MCPDecision, error) {
	effect, err := effectForMode(mode)
	if err != nil {
		return MCPDecision{}, err
	}
	decision.Effect = effect
	decision.Reason = ReasonRugPull
	return decision, nil
}

func selectRule(rules []MCPServerRule, server inventory.MCPServer, observed string) (MCPServerRule, int, bool, error) {
	bestIdx := -1
	bestScore := -1
	var best MCPServerRule
	matched := false
	for i, rule := range rules {
		ok, err := rule.match(server)
		if err != nil {
			return MCPServerRule{}, -1, false, err
		}
		if !ok {
			continue
		}
		score := specificity(rule)
		better := !matched || score > bestScore
		if matched && score == bestScore && rulePinMatches(rule, observed) && !rulePinMatches(best, observed) {
			better = true
		}
		if better {
			best = rule
			bestIdx = i
			bestScore = score
			matched = true
		}
	}
	return best, bestIdx, matched, nil
}

func (r MCPServerRule) match(server inventory.MCPServer) (bool, error) {
	if r.Transport != "" && r.Transport != server.Transport {
		return false, nil
	}
	if r.Name != "" {
		ok, err := globMatch(r.Name, server.Name)
		if err != nil || !ok {
			return false, err
		}
	}
	httpServer := isHTTP(server)
	if r.Command != "" {
		if httpServer || server.CommandOrURL == "" {
			return false, nil
		}
		ok, err := globMatch(r.Command, server.CommandOrURL)
		if err != nil || !ok {
			return false, err
		}
	}
	if r.URL != "" {
		if !httpServer || server.CommandOrURL == "" {
			return false, nil
		}
		ok, err := globMatch(r.URL, server.CommandOrURL)
		if err != nil || !ok {
			return false, err
		}
	}
	if r.Package != "" {
		if httpServer {
			return false, nil
		}
		pkg := packageOf(server.CommandOrURL)
		if pkg == "" {
			return false, nil
		}
		ok, err := globMatch(r.Package, pkg)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

func specificity(rule MCPServerRule) int {
	score := identScore(rule.Command) + identScore(rule.URL) + identScore(rule.Package)
	if rule.Name != "" {
		if isWild(rule.Name) {
			score += 1
		} else {
			score += 3
		}
	}
	if rule.Transport != "" {
		score += 2
	}
	return score
}

func identScore(pattern string) int {
	if pattern == "" {
		return 0
	}
	if isWild(pattern) {
		return 2
	}
	return 8
}

func isWild(pattern string) bool {
	return strings.ContainsAny(pattern, "*?[")
}

func rulePinMatches(rule MCPServerRule, observed string) bool {
	if rule.ToolsetHash == "" || observed == "" {
		return false
	}
	return normHash(rule.ToolsetHash) == observed
}

func baseDecision(server inventory.MCPServer) MCPDecision {
	return MCPDecision{
		FamilyID:     server.FamilyID,
		Name:         server.Name,
		Transport:    server.Transport,
		CommandOrURL: server.CommandOrURL,
		Disabled:     server.Disabled,
	}
}

func matchingFinding(server inventory.MCPServer, findings []inventory.Finding) (inventory.Finding, bool) {
	var found inventory.Finding
	ok := false
	for _, finding := range findings {
		if finding.Kind != inventory.FindingToolsetChange {
			continue
		}
		if finding.CommandOrURL != server.CommandOrURL {
			continue
		}
		if finding.FamilyID != "" && server.FamilyID != "" && finding.FamilyID != server.FamilyID {
			continue
		}
		if finding.ServerName != "" && server.Name != "" && finding.ServerName != server.Name {
			continue
		}
		if finding.Transport != "" && server.Transport != "" && finding.Transport != server.Transport {
			continue
		}
		found = finding
		ok = true
	}
	return found, ok
}

func canonicalMode(mode string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", "deny", "block", "blocked":
		return "deny", nil
	case "flag", "flagged":
		return "flag", nil
	default:
		return "", fmt.Errorf("%w: mcp mode", ErrInvalid)
	}
}

func effectForMode(mode string) (string, error) {
	canon, err := canonicalMode(mode)
	if err != nil {
		return "", err
	}
	if canon == "flag" {
		return DecisionFlagged, nil
	}
	return DecisionBlocked, nil
}

func normHash(hash string) string {
	return strings.ToLower(strings.TrimSpace(hash))
}

func isHTTP(server inventory.MCPServer) bool {
	switch server.Transport {
	case inventory.TransportHTTP:
		return true
	case inventory.TransportStdio:
		return false
	default:
		return strings.Contains(server.CommandOrURL, "://")
	}
}

func redactServer(server inventory.MCPServer) inventory.MCPServer {
	server.CommandOrURL = redactIdentity(server.Transport, server.CommandOrURL)
	server.ToolsetHash = normHash(server.ToolsetHash)
	return server
}

func redactFindings(findings []inventory.Finding) []inventory.Finding {
	out := make([]inventory.Finding, len(findings))
	for i, finding := range findings {
		finding.CommandOrURL = redactIdentity(finding.Transport, finding.CommandOrURL)
		finding.PreviousHash = normHash(finding.PreviousHash)
		finding.CurrentHash = normHash(finding.CurrentHash)
		out[i] = finding
	}
	return out
}

func redactIdentity(transport, commandOrURL string) string {
	if transport == inventory.TransportHTTP || strings.Contains(commandOrURL, "://") {
		return sanitizeURL(commandOrURL)
	}
	return commandOrURL
}

// sanitizeURL drops userinfo, query, and fragment. Those are where tokens
// show up. The scheme, host, and path stay. A non-URL keeps its path and
// loses a query or fragment.
func sanitizeURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		if i := strings.IndexAny(raw, "?#"); i >= 0 {
			return raw[:i]
		}
		return raw
	}
	parsed.User = nil
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String()
}

func rejectSecretURL(pattern string) error {
	if strings.ContainsAny(pattern, "?#") {
		return fmt.Errorf("%w: url", ErrInvalid)
	}
	host := pattern
	if i := strings.Index(pattern, "://"); i >= 0 {
		host = pattern[i+3:]
	}
	if i := strings.Index(host, "/"); i >= 0 {
		host = host[:i]
	}
	if strings.Contains(host, "@") {
		return fmt.Errorf("%w: url", ErrInvalid)
	}
	return nil
}

var runners = map[string]struct{}{
	"npx": {}, "npm": {}, "pnpm": {}, "yarn": {}, "bunx": {}, "bun": {},
	"uvx": {}, "uv": {}, "pipx": {}, "docker": {}, "podman": {},
	"python": {}, "python3": {}, "node": {}, "deno": {},
}

var runnerSubcommands = map[string]struct{}{
	"run": {}, "exec": {}, "dlx": {}, "x": {},
}

// packageOf returns the package token of a stdio command. Runners such as
// npx and docker contribute the first real argument, not the runner itself.
// A direct executable contributes its base name.
func packageOf(command string) string {
	args := splitCommand(command)
	if len(args) == 0 {
		return ""
	}
	base := path.Base(args[0])
	if _, ok := runners[base]; !ok {
		return base
	}
	for _, arg := range args[1:] {
		if _, skip := runnerSubcommands[arg]; skip {
			continue
		}
		if strings.HasPrefix(arg, "-") {
			continue
		}
		return arg
	}
	return ""
}

func splitCommand(command string) []string {
	var args []string
	var b strings.Builder
	inQuote := false
	escape := false
	flush := func() {
		if b.Len() == 0 {
			return
		}
		args = append(args, b.String())
		b.Reset()
	}
	for _, r := range command {
		switch {
		case escape:
			b.WriteRune(r)
			escape = false
		case r == '\\' && inQuote:
			escape = true
		case r == '"':
			inQuote = !inQuote
		case !inQuote && unicode.IsSpace(r):
			flush()
		default:
			b.WriteRune(r)
		}
	}
	flush()
	return args
}
