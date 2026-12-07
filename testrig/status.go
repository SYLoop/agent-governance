package testrig

// Status values recorded for one check. SKIPPED-NO-CREDENTIALS is never a pass.
const (
	StatusPass                 = "pass"
	StatusFail                 = "fail"
	StatusSkippedNoCredentials = "SKIPPED-NO-CREDENTIALS"
)

const (
	CheckDetect      = "detect"
	CheckInventory   = "inventory"
	CheckEnforce     = "enforce"
	CheckMCP         = "mcp"
	CheckKill        = "kill"
	CheckLiveEnforce = "live_enforce"
	CheckLiveMCP     = "live_mcp"
	CheckLiveKill    = "live_kill"
)

// Check is one assertion the rig ran for a harness.
type Check struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

// HarnessResult is the machine-readable record for one harness.
type HarnessResult struct {
	Harness        string   `json:"harness"`
	DisplayName    string   `json:"display_name"`
	Level          string   `json:"level"`
	Credentials    string   `json:"credentials"`
	CredentialVars []string `json:"credential_vars,omitempty"`
	Binary         string   `json:"binary,omitempty"`
	Version        string   `json:"version,omitempty"`
	Checks         []Check  `json:"checks"`
}

func failCheck(name, detail string) Check {
	return Check{Name: name, Status: StatusFail, Detail: detail}
}

func passCheck(name, detail string) Check {
	return Check{Name: name, Status: StatusPass, Detail: detail}
}

func skipCheck(name, detail string) Check {
	return Check{Name: name, Status: StatusSkippedNoCredentials, Detail: detail}
}
