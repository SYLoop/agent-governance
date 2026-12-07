package testrig

import (
	"fmt"
	"strings"
)

// Summary is the Markdown table for one rig run.
func Summary(level, enrolment string, results []HarnessResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Live-agent rig\n\nLevel: `%s`\n\nEnrolment: %s\n\n", level, enrolment)
	b.WriteString("| Harness | detect | inventory | enforce | mcp | kill | live_enforce | live_mcp | live_kill |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|---|\n")
	for _, result := range results {
		fmt.Fprintf(&b, "| `%s` |", result.Harness)
		for _, name := range []string{
			CheckDetect, CheckInventory, CheckEnforce, CheckMCP, CheckKill,
			CheckLiveEnforce, CheckLiveMCP, CheckLiveKill,
		} {
			fmt.Fprintf(&b, " %s |", statusOf(result, name))
		}
		b.WriteString("\n")
	}
	b.WriteString("\n")
	for _, result := range results {
		fmt.Fprintf(&b, "## %s\n\n", result.Harness)
		if result.Version != "" {
			fmt.Fprintf(&b, "Version: %s\n\n", result.Version)
		}
		fmt.Fprintf(&b, "Credentials: %s\n\n", result.Credentials)
		for _, check := range result.Checks {
			fmt.Fprintf(&b, "- **%s** `%s`: %s\n", check.Name, check.Status, check.Detail)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func statusOf(result HarnessResult, name string) string {
	for _, check := range result.Checks {
		if check.Name == name {
			return check.Status
		}
	}
	return StatusFail
}
