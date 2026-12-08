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
	wf, err := os.ReadFile(repoRoot(t) + "/.github/workflows/reusable-gate.yml")
	if err != nil {
		t.Fatal(err)
	}
	const marker = "pipeline-standard-version: 1"
	if !strings.Contains(string(doc), marker) || !strings.Contains(string(wf), marker) {
		t.Fatalf("standard version marker %q must be in the doc and the reusable workflow", marker)
	}
}

func TestCIJobsCallTheReusableGate(t *testing.T) {
	root := loadWorkflow(t, ".github/workflows/ci.yml")
	jobs := mapValue(t, root, "jobs")
	for _, name := range mapKeys(t, jobs) {
		job := mapValue(t, jobs, name)
		if name == "ci-gate" {
			if mapValue(t, job, "uses") != nil {
				t.Fatal("ci-gate stays in ci.yml so it can read needs")
			}
			continue
		}
		uses := scalar(t, mapValue(t, job, "uses"))
		if uses != "./.github/workflows/reusable-gate.yml" {
			t.Errorf("%s uses %q", name, uses)
		}
		with := mapValue(t, job, "with")
		if scalar(t, mapValue(t, with, "gate")) != name {
			t.Errorf("%s does not pass its own gate name", name)
		}
	}
}

func TestReusableGatesDoNotContinueOnError(t *testing.T) {
	b, err := os.ReadFile(repoRoot(t) + "/.github/workflows/reusable-gate.yml")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "continue-on-error:") {
		t.Fatal("a reusable gate sets continue-on-error")
	}
	root := loadWorkflow(t, ".github/workflows/reusable-gate.yml")
	on := mapValue(t, root, "on")
	if mapValue(t, on, "workflow_call") == nil {
		t.Fatal("reusable-gate.yml is not a workflow_call")
	}
}
