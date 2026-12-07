// Command assert-skips reads harness JSON from a credential-free rig run
// and exits 1 when a model check was counted as a pass.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/yansigit/agent-governance/testrig"
)

func main() {
	dir := flag.String("dir", "testrig/out", "directory of per-harness JSON")
	flag.Parse()
	results, err := testrig.LoadResults(*dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	reasons := testrig.CredentialFreeModelChecks(results)
	if len(reasons) > 0 {
		for _, reason := range reasons {
			fmt.Fprintln(os.Stderr, reason)
		}
		os.Exit(1)
	}
	fmt.Printf("credential-free model checks: %d harnesses, %d passes, skipped model checks are not passes\n", len(results), testrig.PassCount(results))
}
