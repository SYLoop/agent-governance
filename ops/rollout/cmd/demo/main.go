// Command demo runs a canary rollout against eight endpoint records and
// writes the timeline. One run induces a stale canary heartbeat.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/yansigit/agent-governance/ops/rollout"
)

func main() {
	out := flag.String("out", "ops/rollout/evidence", "directory for the timeline")
	flag.Parse()
	started := time.Now().UTC()
	fail, err := run(true)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	ok, err := run(false)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	finished := time.Now().UTC()
	doc := map[string]any{
		"started_at":    started.Format(time.RFC3339Nano),
		"finished_at":   finished.Format(time.RFC3339Nano),
		"health_window": "30s",
		"endpoints":     8,
		"note":          "Heartbeats are fields on the endpoint records. The live-agent harness install was not run.",
		"failure":       fail,
		"healthy":       ok,
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	raw = append(raw, '\n')
	path := filepath.Join(*out, "timeline.json")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	inv, err := json.MarshalIndent(fail.Inventory, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.WriteFile(filepath.Join(*out, "inventory.json"), append(inv, '\n'), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("failure rolled_back=%v ring=%s events=%d healthy promoted=%v events=%d\n",
		fail.Result.RolledBack, fail.Result.FailedRing, len(fail.Events), ok.Result.Promoted, len(ok.Events))
}

type runDoc struct {
	Result    rollout.Result     `json:"result"`
	Events    []rollout.Event    `json:"events"`
	Inventory []rollout.Endpoint `json:"inventory"`
}

func run(induce bool) (runDoc, error) {
	var last time.Time
	now := func() time.Time {
		t := time.Now().UTC()
		if !t.After(last) {
			t = last.Add(time.Millisecond)
		}
		last = t
		return t
	}
	at := now()
	eps := make([]rollout.Endpoint, 8)
	var canary string
	for i := range eps {
		eps[i] = rollout.Endpoint{
			ID:            fmt.Sprintf("00000000-0000-4000-8000-%012d", i+1),
			Hostname:      fmt.Sprintf("rig-%02d", i+1),
			Version:       "1.0.0",
			Release:       "6b.0",
			Since:         at,
			LastHeartbeat: at,
		}
		if i == 0 {
			canary = eps[i].ID
		}
	}
	c, err := rollout.New(eps, 30*time.Second, now)
	if err != nil {
		return runDoc{}, err
	}
	if induce {
		c.AfterDeploy(func(ring string, ids []string) {
			if ring == "canary" {
				c.Stale(ids)
			}
		})
	}
	res, err := c.Run("6b.1", "1.1.0", []rollout.Ring{
		{Name: "canary", IDs: []string{canary}},
		{Name: "25", Percent: 25},
		{Name: "100", Percent: 100},
	})
	if err != nil {
		return runDoc{}, err
	}
	return runDoc{Result: res, Events: c.Events(), Inventory: c.Inventory()}, nil
}
