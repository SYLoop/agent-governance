package inventory

// SchemaVersion is the inventory report payload version.
// The control plane rejects a report whose schema_version it does not know.
const SchemaVersion = 1

const (
	// TransportStdio is a local command the harness launches.
	TransportStdio = "stdio"
	// TransportHTTP is a remote MCP endpoint. SSE and streamable HTTP both
	// use this value; the design's transport enum is stdio|http.
	TransportHTTP = "http"

	ScopeGlobal  = "global"
	ScopeProject = "project"

	// FindingToolsetChange is the rug-pull event: a known server's tool list
	// or definitions differ from the first sighting.
	FindingToolsetChange = "toolset_change"
	// FindingMalformedConfig means a harness config file or server entry
	// could not be parsed. Other files in the same scan are still reported.
	FindingMalformedConfig = "malformed_config"

	EvidenceBinary = "binary"
	EvidenceConfig = "config"

	// GenerationGrok and GenerationCursor are the two generations of family
	// grok. Cursor was rebranded Grok Build on 2026-11-30.
	GenerationGrok   = "grok"
	GenerationCursor = "cursor"
)

// Report is the inventory payload an endpoint sends for the control plane
// to ingest. It lists harness installations, configured MCP servers, observed
// toolsets, and findings. Env vars, headers, and URL userinfo or query
// strings are not part of this payload.
type Report struct {
	SchemaVersion int               `json:"schema_version"`
	Installations []Installation    `json:"installations"`
	MCPServers    []MCPServer       `json:"mcp_servers"`
	Toolsets      []ToolsetSnapshot `json:"toolsets"`
	Findings      []Finding         `json:"findings"`
}

// Installation is one harness family found on the machine. Cursor CLI and
// Grok Build TUI share family_id grok; generations says which ones were found.
type Installation struct {
	FamilyID    string     `json:"family_id"`
	DisplayName string     `json:"display_name"`
	Generations []string   `json:"generations,omitempty"`
	Evidence    []Evidence `json:"evidence"`
}

// Evidence is a binary or config path that caused a family to be reported.
type Evidence struct {
	Kind       string `json:"kind"`
	Path       string `json:"path"`
	Generation string `json:"generation,omitempty"`
}

// MCPServer is one configured MCP server entry. The same server may appear
// more than once when it is declared in more than one file. toolset_hash is
// set only after a tool list has been observed.
type MCPServer struct {
	FamilyID     string `json:"family_id"`
	Name         string `json:"name"`
	Transport    string `json:"transport"`
	CommandOrURL string `json:"command_or_url"`
	Scope        string `json:"scope"`
	ConfigPath   string `json:"config_path"`
	ProjectPath  string `json:"project_path,omitempty"`
	Disabled     bool   `json:"disabled"`
	ToolsetHash  string `json:"toolset_hash,omitempty"`
}

// ToolsetSnapshot is the tool list observed for one server identity, which
// the control plane stores as a toolset snapshot. Identity is family, name,
// transport, and command_or_url.
type ToolsetSnapshot struct {
	FamilyID     string `json:"family_id"`
	Name         string `json:"name"`
	Transport    string `json:"transport"`
	CommandOrURL string `json:"command_or_url"`
	ToolsetHash  string `json:"toolset_hash"`
	Tools        []Tool `json:"tools"`
}

// Finding is one inventory event. toolset_change is a rug pull against the
// first sighting. malformed_config describes a file the scanner could not use.
type Finding struct {
	Kind         string `json:"kind"`
	FamilyID     string `json:"family_id,omitempty"`
	ServerName   string `json:"server_name,omitempty"`
	Transport    string `json:"transport,omitempty"`
	CommandOrURL string `json:"command_or_url,omitempty"`
	ConfigPath   string `json:"config_path,omitempty"`
	Message      string `json:"message,omitempty"`
	PreviousHash string `json:"previous_hash,omitempty"`
	CurrentHash  string `json:"current_hash,omitempty"`
	FirstSeenAt  string `json:"first_seen_at,omitempty"`
	ObservedAt   string `json:"observed_at,omitempty"`
}
