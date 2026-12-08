package testrig

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func loadWorkflow(t *testing.T, rel string) *yaml.Node {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot(t), rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		t.Fatalf("parse %s: %v", rel, err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 {
		t.Fatalf("%s: want one document", rel)
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		t.Fatalf("%s: root is not a mapping", rel)
	}
	return root
}

func mapValue(t *testing.T, mapping *yaml.Node, key string) *yaml.Node {
	t.Helper()
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		t.Fatalf("want mapping when looking up %q", key)
	}
	for i := 0; i < len(mapping.Content); i += 2 {
		k := mapping.Content[i]
		if k.Value == key {
			return mapping.Content[i+1]
		}
	}
	return nil
}

func mapKeys(t *testing.T, mapping *yaml.Node) []string {
	t.Helper()
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		t.Fatal("want mapping")
	}
	keys := make([]string, 0, len(mapping.Content)/2)
	for i := 0; i < len(mapping.Content); i += 2 {
		keys = append(keys, mapping.Content[i].Value)
	}
	return keys
}

func seqValues(t *testing.T, node *yaml.Node) []string {
	t.Helper()
	if node == nil || node.Kind != yaml.SequenceNode {
		t.Fatalf("want sequence, got %#v", node)
	}
	out := make([]string, 0, len(node.Content))
	for _, item := range node.Content {
		if item.Kind != yaml.ScalarNode {
			t.Fatal("want scalar sequence item")
		}
		out = append(out, item.Value)
	}
	return out
}

func scalar(t *testing.T, node *yaml.Node) string {
	t.Helper()
	if node == nil || node.Kind != yaml.ScalarNode {
		t.Fatal("want scalar")
	}
	return node.Value
}

func TestCIWorkflow(t *testing.T) {
	root := loadWorkflow(t, ".github/workflows/ci.yml")
	on := mapValue(t, root, "on")
	gotOn := mapKeys(t, on)
	slices.Sort(gotOn)
	wantOn := []string{"pull_request", "push"}
	if !slices.Equal(gotOn, wantOn) {
		t.Fatalf("ci on = %v, want %v", gotOn, wantOn)
	}
	push := mapValue(t, on, "push")
	branches := seqValues(t, mapValue(t, push, "branches"))
	if !slices.Equal(branches, []string{"main"}) {
		t.Fatalf("ci push branches = %v", branches)
	}

	perms := mapValue(t, root, "permissions")
	if keys := mapKeys(t, perms); !slices.Equal(keys, []string{"contents"}) || scalar(t, mapValue(t, perms, "contents")) != "read" {
		t.Fatalf("ci permissions = %#v, want contents: read only", keys)
	}

	jobs := mapValue(t, root, "jobs")
	gotJobs := mapKeys(t, jobs)
	slices.Sort(gotJobs)
	wantJobs := []string{"ci-gate", "e2e", "format", "gitguardian", "iac", "install-e2e", "integration-tests", "lint", "live-rig", "perf-smoke", "secret-scan", "supply-chain", "unit-tests", "user-journeys"}
	if !slices.Equal(gotJobs, wantJobs) {
		t.Fatalf("ci jobs = %v, want %v", gotJobs, wantJobs)
	}

	gate := mapValue(t, jobs, "ci-gate")
	if scalar(t, mapValue(t, gate, "if")) != "always()" {
		t.Fatal("ci-gate must run even when a required job fails")
	}
	needs := seqValues(t, mapValue(t, gate, "needs"))
	slices.Sort(needs)
	wantNeeds := []string{"e2e", "format", "gitguardian", "iac", "install-e2e", "integration-tests", "lint", "live-rig", "perf-smoke", "secret-scan", "supply-chain", "unit-tests", "user-journeys"}
	if !slices.Equal(needs, wantNeeds) {
		t.Fatalf("ci-gate needs = %v", needs)
	}

	raw := readRepoFile(t, ".github/workflows/ci.yml")
	for _, banned := range []string{"docker push", "docker build", "git push", "git tag", "image-push", "tag-bump", "release.yml"} {
		if strings.Contains(raw, banned) {
			t.Errorf("ci.yml contains %q", banned)
		}
	}
	scanned := raw + "\n" + readRepoFile(t, ".github/workflows/reusable-gate.yml") + "\n" + readRepoFile(t, "scripts/secret-scan.sh") + "\n" + readRepoFile(t, "scripts/supply-chain.sh") + "\n" + readRepoFile(t, "scripts/require-gitguardian.sh") + "\n" + readRepoFile(t, "deploy/terragrunt/scripts/check.sh")
	for _, required := range []string{
		"make fmt-check", "make lint", "make test", "make integration", "make e2e", "make live-rig",
		"acceptance/perf/smoke.sh", "acceptance/journeys/operator.sh",
		"bash deploy/e2e/install_and_enrol.sh",
		"testrig/cmd/assert-skips",
		"scripts/secret-scan.sh",
		"scripts/supply-chain.sh",
		"scripts/require-gitguardian.sh",
		"gitleaks detect",
		"syft",
		"grype",
		"--fail-on high",
		"govulncheck",
		"npm audit --audit-level=high",
		"GitGuardian Security Checks",
		"deploy/terragrunt/scripts/install.sh",
		"terragrunt hcl format --check",
		"tofu test",
		"tflint",
		"--severity HIGH,CRITICAL",
		"mock_provider",
	} {
		if !strings.Contains(scanned, required) {
			t.Errorf("ci gate files missing %q", required)
		}
	}
}

func TestReleaseGatesDocument(t *testing.T) {
	raw := readRepoFile(t, "docs/release-gates.md")
	for _, required := range []string{
		"automated",
		"manual",
		"--fail-on high",
		"npm audit --audit-level=high",
		"govulncheck",
		"SKIPPED-NO-CREDENTIALS",
		"GitGuardian",
		"trivy config",
		"HIGH,CRITICAL",
	} {
		if !strings.Contains(raw, required) {
			t.Errorf("docs/release-gates.md missing %q", required)
		}
	}
}

func TestPerfWorkflowIsManual(t *testing.T) {
	root := loadWorkflow(t, ".github/workflows/perf.yml")
	on := mapValue(t, root, "on")
	if keys := mapKeys(t, on); !slices.Equal(keys, []string{"workflow_dispatch"}) {
		t.Fatalf("perf on = %v, want only workflow_dispatch", keys)
	}
	perms := mapValue(t, root, "permissions")
	if keys := mapKeys(t, perms); !slices.Equal(keys, []string{"contents"}) || scalar(t, mapValue(t, perms, "contents")) != "read" {
		t.Fatalf("perf permissions = %#v, want contents: read only", keys)
	}
	raw := readRepoFile(t, ".github/workflows/perf.yml")
	if strings.Contains(raw, "pull_request") || strings.Contains(raw, "push:") {
		t.Fatal("perf must not run on pull requests or pushes")
	}
	if !strings.Contains(raw, "acceptance/perf/run.sh") {
		t.Fatal("perf workflow must run the load generator")
	}
	for _, banned := range []string{"PASSWORD=", "agtok_", "postgres://", "BEGIN PRIVATE"} {
		if strings.Contains(raw, banned) {
			t.Errorf("perf.yml contains %q", banned)
		}
	}
}

func TestReleaseWorkflowIsMainOnly(t *testing.T) {
	root := loadWorkflow(t, ".github/workflows/release.yml")
	on := mapValue(t, root, "on")
	if keys := mapKeys(t, on); !slices.Equal(keys, []string{"push"}) {
		t.Fatalf("release on = %v, want only push", keys)
	}
	push := mapValue(t, on, "push")
	branches := seqValues(t, mapValue(t, push, "branches"))
	if !slices.Equal(branches, []string{"main"}) {
		t.Fatalf("release push branches = %v", branches)
	}
	tags := seqValues(t, mapValue(t, push, "tags"))
	if !slices.Equal(tags, []string{"v*.*.*"}) {
		t.Fatalf("release push tags = %v", tags)
	}

	perms := mapValue(t, root, "permissions")
	if keys := mapKeys(t, perms); !slices.Equal(keys, []string{"contents"}) || scalar(t, mapValue(t, perms, "contents")) != "read" {
		t.Fatalf("release permissions = %#v, want contents: read only", keys)
	}

	jobs := mapValue(t, root, "jobs")
	if keys := mapKeys(t, jobs); !slices.Equal(keys, []string{"image-push", "tag-bump"}) {
		t.Fatalf("release jobs = %v", keys)
	}

	image := mapValue(t, jobs, "image-push")
	wantImageIf := "github.event_name == 'push' && (github.ref == 'refs/heads/main' || startsWith(github.ref, 'refs/tags/v'))"
	if scalar(t, mapValue(t, image, "if")) != wantImageIf {
		t.Fatalf("image-push if = %q", scalar(t, mapValue(t, image, "if")))
	}
	tag := mapValue(t, jobs, "tag-bump")
	wantTagIf := "github.event_name == 'push' && github.ref == 'refs/heads/main'"
	if scalar(t, mapValue(t, tag, "if")) != wantTagIf {
		t.Fatalf("tag-bump if = %q", scalar(t, mapValue(t, tag, "if")))
	}

	raw := readRepoFile(t, ".github/workflows/release.yml")
	if strings.Contains(raw, "pull_request") {
		t.Fatal("release must not run on pull requests")
	}
	if !strings.Contains(raw, "docker build") || !strings.Contains(raw, "docker push") {
		t.Fatal("image-push must build and push container images")
	}
	tagSteps := mapValue(t, tag, "steps")
	for _, step := range tagSteps.Content {
		if mapValue(t, step, "uses") != nil {
			t.Fatal("tag-bump must not use an action")
		}
		run := scalar(t, mapValue(t, step, "run"))
		for _, banned := range []string{"docker push", "docker build", "git push", "git tag", "gh release", "gh api"} {
			if strings.Contains(run, banned) {
				t.Errorf("tag-bump run contains %q", banned)
			}
		}
	}
}
