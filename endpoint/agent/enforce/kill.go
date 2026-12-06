package enforce

import (
	"encoding/json"
	"os"
)

// BlockFile is the JSON the endpoint agent writes at state-dir/kill-block.json.
type BlockFile struct {
	Tenant   bool     `json:"tenant"`
	Endpoint bool     `json:"endpoint"`
	Sessions []string `json:"sessions"`
}

// FileKill reads a BlockFile. A missing or unreadable file is an error so a
// configured hook fails closed instead of ignoring a kill it cannot see.
type FileKill struct {
	Path string
}

// Active reports a tenant or endpoint block, or a session id listed in the file.
func (f FileKill) Active(sessionID string) (bool, error) {
	raw, err := os.ReadFile(f.Path)
	if err != nil {
		return false, err
	}
	var body BlockFile
	if err := json.Unmarshal(raw, &body); err != nil {
		return false, err
	}
	if body.Tenant || body.Endpoint {
		return true, nil
	}
	if sessionID == "" {
		return false, nil
	}
	for _, id := range body.Sessions {
		if id == sessionID {
			return true, nil
		}
	}
	return false, nil
}
