// Package local is the local-first endpoint pack behind the agov command:
// hook registration per harness, a default policy, a SQLite hash-chained
// ledger, holds, a local kill, and spend. Nothing here needs a server.
package local

import (
	"errors"
	"os"
	"path/filepath"
)

// TenantID is the chain id the local ledger uses. The local pack has one
// developer and one machine; the team server assigns real tenant ids.
const TenantID = "local"

// Home is the pack's state directory, by default ~/.agov.
type Home struct {
	Root string
}

// DefaultHome reads AGOV_HOME, falling back to ~/.agov.
func DefaultHome() (Home, error) {
	if dir := os.Getenv("AGOV_HOME"); dir != "" {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return Home{}, err
		}
		return Home{Root: abs}, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Home{}, err
	}
	if home == "" {
		return Home{}, errors.New("agov: home directory is unknown; set AGOV_HOME")
	}
	return Home{Root: filepath.Join(home, ".agov")}, nil
}

func (h Home) Policy() string   { return filepath.Join(h.Root, "policy.json") }
func (h Home) Ledger() string   { return filepath.Join(h.Root, "ledger.db") }
func (h Home) Holds() string    { return filepath.Join(h.Root, "holds") }
func (h Home) Kill() string     { return filepath.Join(h.Root, "kill.json") }
func (h Home) State() string    { return filepath.Join(h.Root, "state.json") }
func (h Home) Plugin() string   { return filepath.Join(h.Root, "opencode-plugin.js") }
func (h Home) Sessions() string { return filepath.Join(h.Root, "sessions") }
func (h Home) Budget() string   { return filepath.Join(h.Root, "budget.json") }

// Ensure creates the state directory with owner-only permissions.
func (h Home) Ensure() error {
	if h.Root == "" {
		return errors.New("agov: state directory is empty")
	}
	for _, dir := range []string{h.Root, h.Holds(), h.Sessions()} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	return nil
}
