// Package release records a merge to main and renders the changelog from that ledger.
package release

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

// Results a gate is allowed to have. not-run is recorded; it is not a success.
const (
	ResultSuccess = "success"
	ResultFailure = "failure"
	ResultNotRun  = "not-run"
)

var shaRe = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

// Gate is one CI gate result.
type Gate struct {
	Name   string `json:"name"`
	Result string `json:"result"`
	Detail string `json:"detail,omitempty"`
}

// Record is one release. Version is unique in a ledger.
type Record struct {
	Version    string `json:"version"`
	From       string `json:"from"`
	To         string `json:"to"`
	Gates      []Gate `json:"gates"`
	RecordedAt string `json:"recorded_at"`
}

// Validate rejects a record that would make the changelog indefensible.
func Validate(r Record) error {
	if strings.TrimSpace(r.Version) == "" {
		return errors.New("version is empty")
	}
	if !shaRe.MatchString(r.From) || !shaRe.MatchString(r.To) {
		return errors.New("from and to must be hex commit SHAs")
	}
	if r.From == r.To {
		return errors.New("from and to are the same commit")
	}
	if len(r.Gates) == 0 {
		return errors.New("gates are empty")
	}
	seen := map[string]bool{}
	for _, g := range r.Gates {
		if g.Name == "" {
			return errors.New("gate name is empty")
		}
		if seen[g.Name] {
			return fmt.Errorf("duplicate gate %s", g.Name)
		}
		seen[g.Name] = true
		switch g.Result {
		case ResultSuccess, ResultFailure, ResultNotRun:
		default:
			return fmt.Errorf("gate %s result %q", g.Name, g.Result)
		}
		if g.Result == ResultNotRun && strings.TrimSpace(g.Detail) == "" {
			return fmt.Errorf("gate %s is not-run without a reason", g.Name)
		}
	}
	if _, err := time.Parse(time.RFC3339, r.RecordedAt); err != nil {
		return fmt.Errorf("recorded_at: %w", err)
	}
	return nil
}

// Load reads a ledger. A missing file is an empty ledger.
func Load(path string) ([]Record, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return nil, nil
	}
	var records []Record
	if err := json.Unmarshal(b, &records); err != nil {
		return nil, err
	}
	return records, nil
}

// Append validates the record, rejects a repeated version, and writes the ledger.
func Append(path string, r Record) error {
	if err := Validate(r); err != nil {
		return err
	}
	records, err := Load(path)
	if err != nil {
		return err
	}
	for _, have := range records {
		if have.Version == r.Version {
			return fmt.Errorf("version %s is already in the ledger", r.Version)
		}
	}
	records = append(records, r)
	return Save(path, records)
}

// Save writes records as indented JSON.
func Save(path string, records []Record) error {
	b, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return os.WriteFile(path, b, 0o644)
}

// Changelog renders records in order. Callers commit this file; they do not edit it.
func Changelog(records []Record) string {
	var b strings.Builder
	b.WriteString("# Changelog\n\n")
	b.WriteString("Generated from the release ledger. Do not edit by hand.\n")
	if len(records) == 0 {
		b.WriteString("\nNo releases recorded.\n")
		return b.String()
	}
	for _, r := range records {
		fmt.Fprintf(&b, "\n## %s\n\n", r.Version)
		fmt.Fprintf(&b, "Commits: `%s`..`%s`\n\n", r.From, r.To)
		fmt.Fprintf(&b, "Recorded: %s\n\n", r.RecordedAt)
		for _, g := range r.Gates {
			if g.Detail == "" {
				fmt.Fprintf(&b, "- %s: %s\n", g.Name, g.Result)
				continue
			}
			fmt.Fprintf(&b, "- %s: %s (%s)\n", g.Name, g.Result, g.Detail)
		}
	}
	return b.String()
}
