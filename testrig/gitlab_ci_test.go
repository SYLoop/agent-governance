package testrig

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestGitLabCIJobsMatchGitHub(t *testing.T) {
	root := loadWorkflow(t, ".gitlab-ci.yml")
	for _, key := range []string{"stages", "workflow", "default", "variables", ".go", ".gate_job", ".with_postgres"} {
		if mapValue(t, root, key) == nil {
			t.Errorf("missing %s", key)
		}
	}

	wantJobs := []string{
		"ci-gate", "e2e", "format", "gitguardian", "iac", "image-push", "install-e2e",
		"integration-tests", "lint", "live-rig", "perf", "perf-smoke", "secret-scan",
		"supply-chain", "tag-bump", "unit-tests", "user-journeys",
	}
	var got []string
	for _, key := range mapKeys(t, root) {
		if strings.HasPrefix(key, ".") || key == "stages" || key == "workflow" || key == "default" || key == "variables" {
			continue
		}
		got = append(got, key)
	}
	slices.Sort(got)
	if !slices.Equal(got, wantJobs) {
		t.Fatalf("gitlab jobs = %v, want %v", got, wantJobs)
	}

	workflow := rulesScalars(t, mapValue(t, root, "workflow"))
	for _, want := range []string{"merge_request_event", "CI_DEFAULT_BRANCH", "CI_COMMIT_TAG"} {
		if !strings.Contains(workflow, want) {
			t.Errorf("workflow rules missing %q", want)
		}
	}

	gh := loadWorkflow(t, ".github/workflows/ci.yml")
	ghJobs := mapValue(t, gh, "jobs")
	for _, name := range mapKeys(t, ghJobs) {
		if mapValue(t, root, name) == nil {
			t.Errorf("gitlab file missing GitHub ci job %s", name)
		}
	}

	wantNeeds := []string{"e2e", "format", "gitguardian", "iac", "install-e2e", "integration-tests", "lint", "live-rig", "perf-smoke", "secret-scan", "supply-chain", "unit-tests", "user-journeys"}
	needs := needsNames(t, mapValue(t, root, "ci-gate"))
	slices.Sort(needs)
	if !slices.Equal(needs, wantNeeds) {
		t.Fatalf("ci-gate needs = %v", needs)
	}
	if slices.Contains(needs, "perf") || slices.Contains(needs, "image-push") || slices.Contains(needs, "tag-bump") {
		t.Fatal("ci-gate must not require perf or release jobs")
	}

	gateRules := rulesScalars(t, mapValue(t, root, "ci-gate"))
	if !strings.Contains(gateRules, "always") || !strings.Contains(gateRules, "CI_COMMIT_TAG") {
		t.Fatalf("ci-gate rules = %q", gateRules)
	}

	imagePush := mapValue(t, root, "image-push")
	if n := mapValue(t, imagePush, "needs"); n == nil || n.Kind != yaml.SequenceNode || len(n.Content) != 0 {
		t.Fatal("image-push needs must be empty so it does not wait for ci-gate")
	}
	imageRules := rulesScalars(t, imagePush)
	if !strings.Contains(imageRules, "merge_request_event") || !strings.Contains(imageRules, "never") {
		t.Fatalf("image-push must not run on merge requests: %q", imageRules)
	}
	if !strings.Contains(imageRules, "CI_DEFAULT_BRANCH") || !strings.Contains(imageRules, "CI_COMMIT_TAG") {
		t.Fatalf("image-push rules = %q", imageRules)
	}

	perf := mapValue(t, root, "perf")
	perfRules := rulesScalars(t, perf)
	if !strings.Contains(perfRules, "manual") || !strings.Contains(perfRules, "true") {
		t.Fatalf("perf must be manual and allow_failure: %q", perfRules)
	}
	if strings.Contains(scriptText(t, perf), "pull_request") {
		t.Fatal("perf script must not run on pull requests")
	}
}

func TestGitLabCICommands(t *testing.T) {
	root := loadWorkflow(t, ".gitlab-ci.yml")
	checks := map[string][]string{
		"format":            {"make fmt-check"},
		"lint":              {"make lint", "go mod download", "prelude.sh golangci-lint"},
		"unit-tests":        {"make test"},
		"integration-tests": {"make integration"},
		"install-e2e":       {"bash deploy/e2e/install_and_enrol.sh", "prelude.sh docker"},
		"e2e":               {"make e2e", "prelude.sh node"},
		"live-rig":          {"make live-rig", "testrig/cmd/assert-skips", "prelude.sh node"},
		"perf-smoke":        {"acceptance/perf/smoke.sh", "prelude.sh docker"},
		"user-journeys":     {"acceptance/journeys/operator.sh", "prelude.sh docker", "prelude.sh node"},
		"secret-scan":       {"scripts/install-scanners.sh gitleaks", "scripts/secret-scan.sh"},
		"supply-chain":      {"scripts/install-scanners.sh syft grype", "scripts/supply-chain.sh", "prelude.sh node"},
		"gitguardian":       {"deploy/gitlab/gitguardian.sh"},
		"iac":               {"deploy/terragrunt/scripts/install-tools.sh", "deploy/terragrunt/scripts/install.sh", "deploy/cloudformation/trivy-config.sh"},
		"ci-gate":           {"deploy/gitlab/ci-gate.sh"},
		"perf":              {"acceptance/perf/run.sh", "prelude.sh docker"},
	}
	for name, wants := range checks {
		text := jobText(t, mapValue(t, root, name))
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Errorf("%s missing %q", name, want)
			}
		}
	}

	pg := mapValue(t, root, ".with_postgres")
	if !strings.Contains(jobText(t, pg), "postgres://governance:governance@localhost:5432/governance?sslmode=disable") {
		t.Fatal("database URL drifted from the GitHub Actions jobs")
	}
	if !strings.Contains(jobText(t, pg), "postgres:16") {
		t.Fatal("postgres service image drifted")
	}
	for _, name := range []string{"integration-tests", "e2e", "live-rig"} {
		ext := extendsList(t, mapValue(t, root, name))
		if !slices.Contains(ext, ".with_postgres") {
			t.Errorf("%s should extend .with_postgres, got %v", name, ext)
		}
	}

	journeys := jobText(t, mapValue(t, root, "user-journeys"))
	if !strings.Contains(journeys, `PLAYWRIGHT_WITH_DEPS`) || !strings.Contains(journeys, "1") {
		t.Fatal("user-journeys must set PLAYWRIGHT_WITH_DEPS=1")
	}

	push := scriptText(t, mapValue(t, root, "image-push"))
	for _, want := range []string{
		"docker build",
		"docker push",
		"--password-stdin",
		"deploy/images/api/Dockerfile",
		"deploy/images/gateway/Dockerfile",
		"deploy/images/console/Dockerfile",
		"deploy/images/slot/Dockerfile",
		"${CI_COMMIT_SHA}",
		":latest",
	} {
		if !strings.Contains(push, want) {
			t.Errorf("image-push missing %q", want)
		}
	}
	if strings.Contains(push, "deploy/images/spend/Dockerfile") {
		t.Fatal("image-push publishes an image the GitHub release workflow does not")
	}
	if strings.Contains(push, " -p ") || strings.Contains(push, "git push") || strings.Contains(push, "git tag") {
		t.Fatal("image-push must login with --password-stdin and must not tag or push git")
	}

	bump := scriptText(t, mapValue(t, root, "tag-bump"))
	for _, banned := range []string{"docker push", "docker build", "git push", "git tag", "gh release", "gh api"} {
		if strings.Contains(bump, banned) {
			t.Errorf("tag-bump contains %q", banned)
		}
	}
	if !strings.Contains(bump, "does not create or move version tags") {
		t.Fatal("tag-bump lost the GitHub message")
	}

	raw := readRepoFile(t, ".gitlab-ci.yml")
	for _, want := range []string{"postgres:16", "redis:7-alpine", "nats:2.12.15-alpine", "GIT_DEPTH"} {
		if !strings.Contains(raw, want) {
			t.Errorf("gitlab ci file missing %q", want)
		}
	}
	if strings.Contains(raw, "nats:2.11") {
		t.Fatal("gitlab ci file must not select the nats 2.11 image")
	}
	scanned := raw + "\n" + readRepoFile(t, "deploy/gitlab/gitguardian.sh") + "\n" + readRepoFile(t, "scripts/require-gitguardian.sh") + "\n" + readRepoFile(t, "scripts/secret-scan.sh") + "\n" + readRepoFile(t, "scripts/supply-chain.sh")
	for _, want := range []string{"scripts/require-gitguardian.sh", "gitleaks detect", "syft", "grype", "--fail-on high", "GitGuardian Security Checks"} {
		if !strings.Contains(scanned, want) {
			t.Errorf("gitlab scan path missing %q", want)
		}
	}
}

func TestGitLabCIScripts(t *testing.T) {
	root := repoRoot(t)
	for _, rel := range []string{
		"deploy/gitlab/prelude.sh",
		"deploy/gitlab/ci-gate.sh",
		"deploy/gitlab/gitguardian.sh",
	} {
		cmd := exec.Command("bash", "-n", rel)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("bash -n %s: %v\n%s", rel, err, out)
		}
	}

	pass := t.TempDir()
	jobs := strings.Fields("format lint unit-tests integration-tests install-e2e e2e live-rig perf-smoke user-journeys secret-scan supply-chain gitguardian iac")
	for _, job := range jobs {
		if err := os.WriteFile(filepath.Join(pass, job+".txt"), []byte("success\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("sh", filepath.Join(root, "deploy/gitlab/ci-gate.sh"), pass).CombinedOutput(); err != nil {
		t.Fatalf("ci-gate success fixture: %v\n%s", err, out)
	}

	fail := t.TempDir()
	for _, job := range jobs {
		status := "success\n"
		if job == "lint" {
			status = "failed\n"
		}
		if err := os.WriteFile(filepath.Join(fail, job+".txt"), []byte(status), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("sh", filepath.Join(root, "deploy/gitlab/ci-gate.sh"), fail)
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatal("ci-gate accepted a failed lint job")
	}
	if !strings.Contains(string(out), "lint=failed") || !strings.Contains(string(out), "format=success") {
		t.Fatalf("ci-gate failure output = %q", out)
	}

	missing := t.TempDir()
	cmd = exec.Command("sh", filepath.Join(root, "deploy/gitlab/ci-gate.sh"), missing)
	out, err = cmd.CombinedOutput()
	if err == nil {
		t.Fatal("ci-gate accepted missing status files")
	}
	if !strings.Contains(string(out), "format=missing") {
		t.Fatalf("ci-gate missing output = %q", out)
	}
}

func TestGitLabCINoSecrets(t *testing.T) {
	root := repoRoot(t)
	paths := []string{filepath.Join(root, ".gitlab-ci.yml")}
	entries, err := os.ReadDir(filepath.Join(root, "deploy/gitlab"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		paths = append(paths, filepath.Join(root, "deploy/gitlab", entry.Name()))
	}
	banned := []string{
		"682420200839",
		"AKIA",
		"BEGIN PRIVATE",
		"ghp_",
		"github_pat_",
		"glpat-",
		"xoxb-",
		"AWS_SECRET_ACCESS_KEY=",
	}
	for _, path := range paths {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := string(b)
		for _, secret := range banned {
			if strings.Contains(text, secret) {
				t.Errorf("%s contains %q", path, secret)
			}
		}
	}
}

func TestNATSPinUnchanged(t *testing.T) {
	for _, rel := range []string{
		"deploy/compose.yaml",
		"deploy/helm/agent-governance/values.yaml",
	} {
		text := readRepoFile(t, rel)
		if !strings.Contains(text, "nats:2.12.15-alpine") {
			t.Errorf("%s lost the nats 2.12.15 pin", rel)
		}
		if strings.Contains(text, "nats:2.11") {
			t.Errorf("%s still references nats 2.11", rel)
		}
	}
	mod := readRepoFile(t, "services/messaging/go.mod")
	if !strings.Contains(mod, "github.com/nats-io/nats-server/v2 v2.12.15") {
		t.Fatal("services/messaging no longer requires nats-server v2.12.15")
	}
}

func needsNames(t *testing.T, job *yaml.Node) []string {
	t.Helper()
	n := mapValue(t, job, "needs")
	if n == nil || n.Kind != yaml.SequenceNode {
		t.Fatal("needs is not a sequence")
	}
	out := make([]string, 0, len(n.Content))
	for _, item := range n.Content {
		switch item.Kind {
		case yaml.ScalarNode:
			out = append(out, item.Value)
		case yaml.MappingNode:
			out = append(out, scalar(t, mapValue(t, item, "job")))
		default:
			t.Fatal("unexpected needs item")
		}
	}
	return out
}

func extendsList(t *testing.T, job *yaml.Node) []string {
	t.Helper()
	n := mapValue(t, job, "extends")
	if n == nil {
		return nil
	}
	if n.Kind == yaml.ScalarNode {
		return []string{n.Value}
	}
	return seqValues(t, n)
}

func scriptText(t *testing.T, job *yaml.Node) string {
	t.Helper()
	n := mapValue(t, job, "script")
	if n == nil {
		return ""
	}
	return nodeScalars(n)
}

func jobText(t *testing.T, job *yaml.Node) string {
	t.Helper()
	return nodeScalars(job)
}

func rulesScalars(t *testing.T, job *yaml.Node) string {
	t.Helper()
	n := mapValue(t, job, "rules")
	if n == nil {
		t.Fatal("rules missing")
	}
	return nodeScalars(n)
}

func nodeScalars(n *yaml.Node) string {
	var b strings.Builder
	var walk func(*yaml.Node)
	walk = func(n *yaml.Node) {
		if n == nil {
			return
		}
		if n.Kind == yaml.ScalarNode {
			b.WriteString(n.Value)
			b.WriteByte('\n')
			return
		}
		for _, child := range n.Content {
			walk(child)
		}
	}
	walk(n)
	return b.String()
}
