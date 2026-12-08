package testrig

import (
	"os"
	"strings"
	"testing"
)

func TestPipelineStandardVersion(t *testing.T) {
	doc, err := os.ReadFile(repoRoot(t) + "/docs/pipeline-standard.md")
	if err != nil {
		t.Fatal(err)
	}
	wf, err := os.ReadFile(repoRoot(t) + "/.github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	const marker = "pipeline-standard-version: 2"
	if !strings.Contains(string(doc), marker) || !strings.Contains(string(wf), marker) {
		t.Fatalf("standard version marker %q must be in the doc and ci.yml", marker)
	}
}

func TestCIJobsAreSingleJobs(t *testing.T) {
	root := loadWorkflow(t, ".github/workflows/ci.yml")
	jobs := mapValue(t, root, "jobs")
	for _, name := range mapKeys(t, jobs) {
		job := mapValue(t, jobs, name)
		if mapValue(t, job, "uses") != nil {
			t.Fatalf("%s calls a reusable workflow; each gate must be one job in ci.yml", name)
		}
		if mapValue(t, job, "steps") == nil {
			t.Fatalf("%s has no steps", name)
		}
	}
}

func TestCIGatesDoNotContinueOnError(t *testing.T) {
	b, err := os.ReadFile(repoRoot(t) + "/.github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "continue-on-error:") {
		t.Fatal("ci.yml sets continue-on-error")
	}
}
