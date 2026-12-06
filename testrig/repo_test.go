package testrig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		git := filepath.Join(dir, ".git")
		if info, err := os.Stat(git); err == nil && info.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("git root not found from " + dir)
		}
		dir = parent
	}
}

func readRepoFile(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot(t), rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(b)
}

func TestLayout(t *testing.T) {
	root := repoRoot(t)
	dirs := []string{
		"contracts/audit",
		"contracts/harness",
		"contracts/inventory",
		"contracts/policy",
		"contracts/rbac",
		"contracts/registry",
		"contracts/spend",
		"services/api",
		"services/store",
		"services/gateway",
		"services/policy",
		"services/audit",
		"services/spend",
		"endpoint/agent",
		"console",
		"deploy/helm",
		"deploy/terragrunt",
		"docs/templates",
		"testrig",
		".github/workflows",
	}
	files := []string{
		"README.md",
		"BUILD-REPORT.md",
		"TEST-REPORT.md",
		"Makefile",
		"go.work",
		".golangci.yml",
		".gitignore",
		"docs/templates/README.md",
		"docs/templates/TEST-REPORT.md",
		"docs/templates/BUILD-REPORT.md",
		"docs/templates/COMPLETION-REPORT.md",
		".github/workflows/ci.yml",
		".github/workflows/release.yml",
		"console/README.md",
		"deploy/README.md",
		"deploy/helm/README.md",
		"deploy/terragrunt/README.md",
		"services/spend/BUILD-REPORT.md",
		"services/spend/TEST-REPORT.md",
		"services/spend/pricing.example.json",
	}
	for _, dir := range dirs {
		info, err := os.Stat(filepath.Join(root, dir))
		if err != nil {
			t.Errorf("missing directory %s: %v", dir, err)
			continue
		}
		if !info.IsDir() {
			t.Errorf("%s is not a directory", dir)
		}
	}
	for _, file := range files {
		info, err := os.Stat(filepath.Join(root, file))
		if err != nil {
			t.Errorf("missing file %s: %v", file, err)
			continue
		}
		if info.IsDir() {
			t.Errorf("%s is a directory", file)
		}
	}
}

func TestGoWorkUsesModules(t *testing.T) {
	text := readRepoFile(t, "go.work")
	want := []string{
		"./contracts/audit",
		"./contracts/enrolment",
		"./contracts/harness",
		"./contracts/inventory",
		"./contracts/policy",
		"./contracts/rbac",
		"./contracts/registry",
		"./contracts/spend",
		"./console",
		"./services/api",
		"./services/gateway",
		"./services/policy",
		"./services/audit",
		"./services/spend",
		"./services/store",
		"./endpoint/agent",
		"./testrig",
	}
	for _, mod := range want {
		if !strings.Contains(text, mod) {
			t.Errorf("go.work missing %s", mod)
		}
	}
	if !strings.Contains(text, "go 1.27") {
		t.Errorf("go.work language version is not 1.27:\n%s", text)
	}
}

func TestModulePaths(t *testing.T) {
	root := repoRoot(t)
	modules := []string{
		"contracts/audit",
		"contracts/enrolment",
		"contracts/harness",
		"contracts/inventory",
		"contracts/policy",
		"contracts/rbac",
		"contracts/registry",
		"contracts/spend",
		"console",
		"services/api",
		"services/gateway",
		"services/policy",
		"services/audit",
		"services/spend",
		"services/store",
		"endpoint/agent",
		"testrig",
	}
	for _, mod := range modules {
		path := filepath.Join(root, mod, "go.mod")
		b, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("read %s: %v", path, err)
			continue
		}
		first := strings.TrimSpace(strings.Split(string(b), "\n")[0])
		want := "module github.com/yansigit/agent-governance/" + mod
		if first != want {
			t.Errorf("%s first line = %q, want %q", mod, first, want)
		}
	}
}

func TestReportTemplates(t *testing.T) {
	checks := map[string][]string{
		"docs/templates/TEST-REPORT.md": {
			"# TEST-REPORT",
			"## Commands",
			"## Unit tests",
			"## Integration tests",
			"## End-to-end tests",
			"## Live tests",
			"## User-perspective tests",
			"## Performance",
			"## Failures and negatives",
			"## Evidence",
		},
		"docs/templates/BUILD-REPORT.md": {
			"# BUILD-REPORT",
			"## What was built",
			"## Commands",
			"## Test results",
			"## Evidence",
			"## Honest negatives",
		},
		"docs/templates/COMPLETION-REPORT.md": {
			"# COMPLETION-REPORT",
			"## Design references",
			"## Status by design section",
			"done",
			"partial",
			"missing",
			"## Honest negatives",
		},
	}
	for rel, phrases := range checks {
		text := readRepoFile(t, rel)
		for _, phrase := range phrases {
			if !strings.Contains(text, phrase) {
				t.Errorf("%s missing %q", rel, phrase)
			}
		}
	}
}

func TestReportPlacementNote(t *testing.T) {
	text := readRepoFile(t, "docs/templates/README.md")
	phrases := []string{
		"Filled reports belong in the package directory",
		"docs/templates",
		"TEST-REPORT.md",
		"BUILD-REPORT.md",
		"COMPLETION-REPORT.md",
		"repository root",
	}
	for _, phrase := range phrases {
		if !strings.Contains(text, phrase) {
			t.Errorf("placement note missing %q", phrase)
		}
	}
}
