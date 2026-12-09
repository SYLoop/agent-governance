//go:build integration

package federation_test

import (
	"os"
	"os/exec"
	"testing"
)

func run(t *testing.T, env []string, script string, args ...string) {
	t.Helper()
	cmd := exec.Command("bash", append([]string{script}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	t.Logf("%s\n%s", script, out)
	if err != nil {
		t.Fatalf("%s: %v", script, err)
	}
}

// TestSupergraphComposes fails the build when the subgraph schemas conflict
// or when the committed supergraph.graphql is stale.
func TestSupergraphComposes(t *testing.T) {
	run(t, nil, "scripts/install-tools.sh")
	run(t, nil, "scripts/compose.sh")
}

// TestEndToEnd runs the gateway against the real control plane and spend
// service and checks every acceptance scenario.
func TestEndToEnd(t *testing.T) {
	if os.Getenv("GOVERNANCE_TEST_DATABASE_URL") == "" {
		t.Fatal("GOVERNANCE_TEST_DATABASE_URL is required")
	}
	run(t, []string{"EVIDENCE=" + t.TempDir()}, "e2e/run.sh")
}
