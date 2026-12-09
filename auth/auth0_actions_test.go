package auth_test

import (
	"os/exec"
	"testing"
)

// The Auth0 Actions decide which claims Auth0 puts in tokens; Verify trusts
// those claims, so their tests run with this package's.
func TestAuth0Actions(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal("node is required to test deploy/terragrunt/modules/auth0/actions")
	}
	out, err := exec.Command(node, "--test", "../deploy/terragrunt/modules/auth0/actions/actions.test.js").CombinedOutput()
	t.Logf("%s", out)
	if err != nil {
		t.Fatal(err)
	}
}
