package testrig

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// PassCount is the number of checks whose status is pass.
// SKIPPED-NO-CREDENTIALS is not a pass.
func PassCount(results []HarnessResult) int {
	n := 0
	for _, result := range results {
		for _, check := range result.Checks {
			if check.Status == StatusPass {
				n++
			}
		}
	}
	return n
}

func modelPassCount(results []HarnessResult) int {
	n := 0
	for _, result := range results {
		for _, check := range result.Checks {
			if modelCheck(check.Name) && check.Status == StatusPass {
				n++
			}
		}
	}
	return n
}

// ModelSkipCountedAsPass reports model checks recorded as pass when the
// harness had no credentials. A skipped check is a different status and is
// not a pass. A pass with credentials present is a model call that ran.
func ModelSkipCountedAsPass(results []HarnessResult) []string {
	var reasons []string
	for _, result := range results {
		if result.Credentials == "present" {
			continue
		}
		for _, check := range result.Checks {
			if modelCheck(check.Name) && check.Status == StatusPass {
				reasons = append(reasons, fmt.Sprintf("%s %s is pass with credentials %q", result.Harness, check.Name, result.Credentials))
			}
		}
	}
	return reasons
}

// CredentialFreeModelChecks is the credential-free exit rule for model
// checks. Each harness must have no credentials, and live_enforce, live_mcp,
// and live_kill must be SKIPPED-NO-CREDENTIALS. A pass fails this rule.
func CredentialFreeModelChecks(results []HarnessResult) []string {
	if len(results) == 0 {
		return []string{"no harness results"}
	}
	want := []string{CheckLiveEnforce, CheckLiveMCP, CheckLiveKill}
	var reasons []string
	for _, result := range results {
		if result.Credentials != "absent" {
			reasons = append(reasons, fmt.Sprintf("%s credentials %q, want absent", result.Harness, result.Credentials))
		}
		have := map[string]string{}
		for _, check := range result.Checks {
			have[check.Name] = check.Status
		}
		for _, name := range want {
			status, ok := have[name]
			if !ok {
				reasons = append(reasons, fmt.Sprintf("%s missing %s", result.Harness, name))
				continue
			}
			if status == StatusPass {
				reasons = append(reasons, fmt.Sprintf("%s %s counted as pass", result.Harness, name))
			}
			if status != StatusSkippedNoCredentials {
				reasons = append(reasons, fmt.Sprintf("%s %s = %q, want %s", result.Harness, name, status, StatusSkippedNoCredentials))
			}
		}
	}
	return append(reasons, ModelSkipCountedAsPass(results)...)
}

func modelCheck(name string) bool {
	switch name {
	case CheckLiveEnforce, CheckLiveMCP, CheckLiveKill:
		return true
	default:
		return false
	}
}

// LoadResults reads one harness JSON object per file. Files that are JSON
// objects without a harness id are ignored. A file that is not JSON is an error.
func LoadResults(dir string) ([]HarnessResult, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []HarnessResult
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		var one HarnessResult
		if err := json.Unmarshal(body, &one); err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		if one.Harness == "" {
			continue
		}
		out = append(out, one)
	}
	return out, nil
}
