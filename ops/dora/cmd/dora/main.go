// Command dora reads an events file and writes the metrics report.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/yansigit/agent-governance/ops/dora"
)

func main() {
	events := flag.String("events", "ops/dora/evidence/events.json", "events file")
	out := flag.String("out", "ops/dora/evidence/report.json", "report path")
	flag.Parse()
	ev, err := dora.Load(*events)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	rep, err := dora.Compute(ev)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	raw, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	raw = append(raw, '\n')
	if err := os.WriteFile(*out, raw, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	mttr := "not computed"
	if rep.MTTRComputed {
		mttr = fmt.Sprintf("%.3f", rep.MTTRSeconds)
	}
	fmt.Printf("deployments=%d deploys_per_day=%.6f lead_time_seconds=%.3f change_failure_rate=%.3f failed=%d mttr=%s\n",
		rep.Deployments, rep.DeploysPerDay, rep.LeadTimeSeconds, rep.ChangeFailureRate, rep.FailedReleases, mttr)
}
