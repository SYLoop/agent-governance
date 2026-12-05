package inventory

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/yansigit/agent-governance/contracts/harness"
	contract "github.com/yansigit/agent-governance/contracts/inventory"
)

// Options selects the filesystem a scan reads. BinDirs nil searches PATH.
// An empty BinDirs slice searches no directories, which keeps tests off the
// host PATH. The scan does not execute binaries and does not read
// CLAUDE_CONFIG_DIR, XDG_CONFIG_HOME, or CODEX_HOME.
type Options struct {
	HomeDir     string
	ProjectDirs []string
	BinDirs     []string
}

// Toolset is an observed MCP tool list for one configured server. The
// identity fields must match the sanitized command_or_url from the scan.
// Live probing of MCP servers is a later component; callers pass tool lists
// they have already collected.
type Toolset struct {
	FamilyID     string
	Name         string
	Transport    string
	CommandOrURL string
	Tools        []contract.Tool
}

type evidenceSet struct {
	items       []contract.Evidence
	generations map[string]struct{}
}

// Collect scans opts and returns the control-plane inventory report.
// store may be nil. When it is set, each toolset is compared to the first
// sighting and a toolset_change finding is emitted when the hash differs.
// A toolset that matches no configured server is ignored.
func Collect(opts Options, store Store, toolsets []Toolset, now time.Time) (contract.Report, error) {
	if opts.HomeDir == "" {
		return contract.Report{}, errors.New("inventory: home directory is required")
	}
	home, err := filepath.Abs(opts.HomeDir)
	if err != nil {
		return contract.Report{}, err
	}
	info, err := os.Stat(home)
	if err != nil {
		return contract.Report{}, err
	}
	if !info.IsDir() {
		return contract.Report{}, fmt.Errorf("inventory: home %s is not a directory", home)
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	projects := make([]string, 0, len(opts.ProjectDirs))
	for _, dir := range opts.ProjectDirs {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return contract.Report{}, err
		}
		stat, err := os.Stat(abs)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return contract.Report{}, err
		}
		if !stat.IsDir() {
			continue
		}
		projects = append(projects, abs)
	}

	binDirs := opts.BinDirs
	if binDirs == nil {
		binDirs = filepath.SplitList(os.Getenv("PATH"))
	}

	state := &scanner{home: home, projects: projects, binDirs: binDirs}
	state.scanClaude()
	state.scanOpenCode()
	state.scanCodex()
	state.scanGrok()
	state.scanAntigravity()

	report := contract.Report{
		SchemaVersion: contract.SchemaVersion,
		Installations: state.installations(),
		MCPServers:    state.servers,
		Toolsets:      []contract.ToolsetSnapshot{},
		Findings:      append([]contract.Finding{}, state.findings...),
	}
	if err := applyToolsets(&report, store, toolsets, now); err != nil {
		return contract.Report{}, err
	}
	return report, nil
}

type scanner struct {
	home     string
	projects []string
	binDirs  []string
	evidence map[string]*evidenceSet
	servers  []contract.MCPServer
	findings []contract.Finding
}

func (s *scanner) addEvidence(family, kind, path, generation string) {
	if s.evidence == nil {
		s.evidence = map[string]*evidenceSet{}
	}
	set := s.evidence[family]
	if set == nil {
		set = &evidenceSet{generations: map[string]struct{}{}}
		s.evidence[family] = set
	}
	set.items = append(set.items, contract.Evidence{Kind: kind, Path: path, Generation: generation})
	if generation != "" {
		set.generations[generation] = struct{}{}
	}
}

func (s *scanner) addBinary(family, name, generation string) {
	for _, dir := range s.binDirs {
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode()&0o111 == 0 {
			continue
		}
		s.addEvidence(family, contract.EvidenceBinary, path, generation)
	}
}

func (s *scanner) addDir(family, path, generation string) {
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return
	}
	s.addEvidence(family, contract.EvidenceConfig, path, generation)
}

func (s *scanner) readConfig(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("not a file")
	}
	if info.Size() > maxConfigBytes {
		return nil, fmt.Errorf("config file exceeds 2MiB")
	}
	return os.ReadFile(path)
}

func (s *scanner) noteMalformed(family, path, message string) {
	s.findings = append(s.findings, contract.Finding{
		Kind:       contract.FindingMalformedConfig,
		FamilyID:   family,
		ConfigPath: path,
		Message:    message,
	})
}

func (s *scanner) addParsed(family, scope, configPath, projectPath string, servers []parsedServer) {
	for _, server := range servers {
		if server.err != "" {
			s.findings = append(s.findings, contract.Finding{
				Kind:       contract.FindingMalformedConfig,
				FamilyID:   family,
				ServerName: server.name,
				ConfigPath: configPath,
				Message:    server.err,
			})
			continue
		}
		item := contract.MCPServer{
			FamilyID:     family,
			Name:         server.name,
			Transport:    server.transport,
			CommandOrURL: server.command,
			Scope:        scope,
			ConfigPath:   configPath,
			Disabled:     server.disabled,
		}
		if scope == contract.ScopeProject {
			item.ProjectPath = projectPath
		}
		s.servers = append(s.servers, item)
	}
}

func (s *scanner) scanClaude() {
	const family = "claude-code"
	s.addBinary(family, "claude", "")
	s.addDir(family, filepath.Join(s.home, ".claude"), "")
	s.loadClaudeFile(filepath.Join(s.home, ".claude.json"))
	for _, project := range s.projects {
		path := filepath.Join(project, ".mcp.json")
		s.loadRootMCP(family, contract.ScopeProject, path, project, false)
	}
}

func (s *scanner) loadClaudeFile(path string) {
	const family = "claude-code"
	body, err := s.readConfig(path)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	s.addEvidence(family, contract.EvidenceConfig, path, "")
	if err != nil {
		s.noteMalformed(family, path, err.Error())
		return
	}
	root, err := parseJSONServers(body, false)
	if err != nil {
		s.noteMalformed(family, path, err.Error())
		return
	}
	global, err := mcpServersFromRoot(root)
	if err != nil {
		s.noteMalformed(family, path, err.Error())
	} else {
		s.addParsed(family, contract.ScopeGlobal, path, "", global)
	}
	projects, _ := root["projects"].(map[string]any)
	for _, projectPath := range sortedKeys(projects) {
		entry, ok := projects[projectPath].(map[string]any)
		if !ok {
			continue
		}
		raw, ok := entry["mcpServers"]
		if !ok {
			continue
		}
		servers, err := parseServerMap(raw)
		if err != nil {
			s.noteMalformed(family, path, fmt.Sprintf("project %s: %s", projectPath, err.Error()))
			continue
		}
		s.addParsed(family, contract.ScopeProject, path, projectPath, servers)
	}
}

func (s *scanner) loadRootMCP(family, scope, path, projectPath string, jsonc bool) {
	body, err := s.readConfig(path)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	generation := ""
	if family == "grok" {
		generation = contract.GenerationCursor
	}
	s.addEvidence(family, contract.EvidenceConfig, path, generation)
	if err != nil {
		s.noteMalformed(family, path, err.Error())
		return
	}
	root, err := parseJSONServers(body, jsonc)
	if err != nil {
		s.noteMalformed(family, path, err.Error())
		return
	}
	servers, err := mcpServersFromRoot(root)
	if err != nil {
		s.noteMalformed(family, path, err.Error())
		return
	}
	s.addParsed(family, scope, path, projectPath, servers)
}

func (s *scanner) scanOpenCode() {
	const family = "opencode"
	s.addBinary(family, "opencode", "")
	globalDir := filepath.Join(s.home, ".config", "opencode")
	for _, name := range []string{"opencode.json", "opencode.jsonc"} {
		s.loadOpenCode(filepath.Join(globalDir, name), contract.ScopeGlobal, "")
	}
	for _, project := range s.projects {
		for _, rel := range []string{"opencode.json", "opencode.jsonc", filepath.Join(".opencode", "opencode.json"), filepath.Join(".opencode", "opencode.jsonc")} {
			s.loadOpenCode(filepath.Join(project, rel), contract.ScopeProject, project)
		}
	}
}

func (s *scanner) loadOpenCode(path, scope, projectPath string) {
	const family = "opencode"
	body, err := s.readConfig(path)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	s.addEvidence(family, contract.EvidenceConfig, path, "")
	if err != nil {
		s.noteMalformed(family, path, err.Error())
		return
	}
	servers, err := parseOpenCode(body)
	if err != nil {
		s.noteMalformed(family, path, err.Error())
		return
	}
	s.addParsed(family, scope, path, projectPath, servers)
}

func (s *scanner) scanCodex() {
	const family = "codex"
	s.addBinary(family, "codex", "")
	s.addDir(family, filepath.Join(s.home, ".codex"), "")
	s.loadTOML(family, contract.ScopeGlobal, filepath.Join(s.home, ".codex", "config.toml"), "", "")
	for _, project := range s.projects {
		s.loadTOML(family, contract.ScopeProject, filepath.Join(project, ".codex", "config.toml"), project, "")
	}
}

func (s *scanner) scanGrok() {
	const family = "grok"
	s.addBinary(family, "grok", contract.GenerationGrok)
	s.addDir(family, filepath.Join(s.home, ".grok"), contract.GenerationGrok)
	s.loadTOML(family, contract.ScopeGlobal, filepath.Join(s.home, ".grok", "config.toml"), "", contract.GenerationGrok)
	for _, project := range s.projects {
		s.loadTOML(family, contract.ScopeProject, filepath.Join(project, ".grok", "config.toml"), project, contract.GenerationGrok)
	}

	s.addBinary(family, "cursor", contract.GenerationCursor)
	s.addBinary(family, "cursor-agent", contract.GenerationCursor)
	s.addDir(family, filepath.Join(s.home, ".cursor"), contract.GenerationCursor)
	s.loadRootMCP(family, contract.ScopeGlobal, filepath.Join(s.home, ".cursor", "mcp.json"), "", false)
	for _, project := range s.projects {
		s.loadRootMCP(family, contract.ScopeProject, filepath.Join(project, ".cursor", "mcp.json"), project, false)
	}
}

func (s *scanner) scanAntigravity() {
	const family = "agy"
	s.addBinary(family, "agy", "")
	s.addDir(family, filepath.Join(s.home, ".gemini", "antigravity-cli"), "")
	s.loadRootMCP(family, contract.ScopeGlobal, filepath.Join(s.home, ".gemini", "config", "mcp_config.json"), "", false)
	for _, project := range s.projects {
		s.loadRootMCP(family, contract.ScopeProject, filepath.Join(project, ".agents", "mcp_config.json"), project, false)
	}
}

func (s *scanner) loadTOML(family, scope, path, projectPath, generation string) {
	body, err := s.readConfig(path)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	s.addEvidence(family, contract.EvidenceConfig, path, generation)
	if err != nil {
		s.noteMalformed(family, path, err.Error())
		return
	}
	servers, disabled, err := parseTOMLServers(body)
	if err != nil {
		s.noteMalformed(family, path, err.Error())
		return
	}
	for _, name := range disabled {
		server, ok := servers[name]
		if !ok {
			continue
		}
		server.disabled = true
		servers[name] = server
	}
	names := make([]string, 0, len(servers))
	for name := range servers {
		names = append(names, name)
	}
	sort.Strings(names)
	ordered := make([]parsedServer, 0, len(names))
	for _, name := range names {
		ordered = append(ordered, servers[name])
	}
	s.addParsed(family, scope, path, projectPath, ordered)
}

func (s *scanner) installations() []contract.Installation {
	if len(s.evidence) == 0 {
		return []contract.Installation{}
	}
	var out []contract.Installation
	for _, family := range harness.All() {
		set := s.evidence[family.ID]
		if set == nil || len(set.items) == 0 {
			continue
		}
		items := append([]contract.Evidence{}, set.items...)
		sort.Slice(items, func(i, j int) bool {
			if items[i].Generation != items[j].Generation {
				return items[i].Generation < items[j].Generation
			}
			if items[i].Kind != items[j].Kind {
				return items[i].Kind < items[j].Kind
			}
			return items[i].Path < items[j].Path
		})
		inst := contract.Installation{
			FamilyID:    family.ID,
			DisplayName: family.DisplayName,
			Evidence:    items,
		}
		if len(set.generations) > 0 {
			gens := make([]string, 0, len(set.generations))
			for generation := range set.generations {
				gens = append(gens, generation)
			}
			sort.Strings(gens)
			inst.Generations = gens
		}
		out = append(out, inst)
	}
	return out
}

func familyRank(id string) int {
	for i, family := range harness.All() {
		if family.ID == id {
			return i
		}
	}
	return len(harness.All())
}

func scopeRank(scope string) int {
	if scope == contract.ScopeGlobal {
		return 0
	}
	return 1
}

func sortServers(servers []contract.MCPServer) {
	sort.Slice(servers, func(i, j int) bool {
		a, b := servers[i], servers[j]
		if familyRank(a.FamilyID) != familyRank(b.FamilyID) {
			return familyRank(a.FamilyID) < familyRank(b.FamilyID)
		}
		if scopeRank(a.Scope) != scopeRank(b.Scope) {
			return scopeRank(a.Scope) < scopeRank(b.Scope)
		}
		if a.ConfigPath != b.ConfigPath {
			return a.ConfigPath < b.ConfigPath
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.CommandOrURL < b.CommandOrURL
	})
}

func applyToolsets(report *contract.Report, store Store, toolsets []Toolset, now time.Time) error {
	sortServers(report.MCPServers)
	if report.Findings == nil {
		report.Findings = []contract.Finding{}
	}
	type identity struct {
		family, name, transport, command string
	}
	seen := map[identity][]contract.Tool{}
	var order []identity
	for _, toolset := range toolsets {
		id := identity{toolset.FamilyID, toolset.Name, toolset.Transport, toolset.CommandOrURL}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = toolset.Tools
		order = append(order, id)
	}
	for _, id := range order {
		tools := seen[id]
		var matched []int
		for i, server := range report.MCPServers {
			if server.FamilyID == id.family && server.Name == id.name && server.Transport == id.transport && server.CommandOrURL == id.command {
				matched = append(matched, i)
			}
		}
		if len(matched) == 0 {
			continue
		}
		var baseline string
		var firstSeen time.Time
		var haveBaseline bool
		if store != nil {
			prev, ok, err := store.Get(id.family, id.name, id.transport, id.command)
			if err != nil {
				return err
			}
			if ok {
				haveBaseline = true
				baseline = prev.BaselineHash
				firstSeen = prev.FirstSeenAt
			}
		}
		current, changed, err := contract.ToolsetChange(baseline, tools)
		if err != nil {
			return err
		}
		for _, index := range matched {
			report.MCPServers[index].ToolsetHash = current
		}
		copied := append([]contract.Tool(nil), tools...)
		sort.SliceStable(copied, func(i, j int) bool {
			return copied[i].Name < copied[j].Name
		})
		report.Toolsets = append(report.Toolsets, contract.ToolsetSnapshot{
			FamilyID:     id.family,
			Name:         id.name,
			Transport:    id.transport,
			CommandOrURL: id.command,
			ToolsetHash:  current,
			Tools:        copied,
		})
		if store == nil {
			continue
		}
		if !haveBaseline {
			firstSeen = now
			baseline = current
		}
		if changed {
			report.Findings = append(report.Findings, contract.Finding{
				Kind:         contract.FindingToolsetChange,
				FamilyID:     id.family,
				ServerName:   id.name,
				Transport:    id.transport,
				CommandOrURL: id.command,
				PreviousHash: baseline,
				CurrentHash:  current,
				FirstSeenAt:  firstSeen.UTC().Format(time.RFC3339),
				ObservedAt:   now.Format(time.RFC3339),
			})
		}
		if err := store.Put(Sighting{
			FamilyID:     id.family,
			Name:         id.name,
			Transport:    id.transport,
			CommandOrURL: id.command,
			BaselineHash: baseline,
			LatestHash:   current,
			FirstSeenAt:  firstSeen.UTC(),
			LastSeenAt:   now,
		}); err != nil {
			return err
		}
	}
	sort.Slice(report.Findings, func(i, j int) bool {
		a, b := report.Findings[i], report.Findings[j]
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		if a.ConfigPath != b.ConfigPath {
			return a.ConfigPath < b.ConfigPath
		}
		if a.ServerName != b.ServerName {
			return a.ServerName < b.ServerName
		}
		return a.Message < b.Message
	})
	return nil
}
