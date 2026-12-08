package rollout

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestCommittedTimeline(t *testing.T) {
	raw, err := os.ReadFile("evidence/timeline.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		StartedAt  string `json:"started_at"`
		FinishedAt string `json:"finished_at"`
		Endpoints  int    `json:"endpoints"`
		Failure    struct {
			Result struct {
				Promoted   bool   `json:"promoted"`
				RolledBack bool   `json:"rolled_back"`
				FailedRing string `json:"failed_ring"`
			} `json:"result"`
			Events []Event `json:"events"`
		} `json:"failure"`
		Healthy struct {
			Result struct {
				Promoted bool `json:"promoted"`
			} `json:"result"`
			Events []Event `json:"events"`
		} `json:"healthy"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	start, err := time.Parse(time.RFC3339Nano, doc.StartedAt)
	if err != nil {
		t.Fatal(err)
	}
	end, err := time.Parse(time.RFC3339Nano, doc.FinishedAt)
	if err != nil {
		t.Fatal(err)
	}
	if !end.After(start) {
		t.Fatalf("timeline window %s .. %s", doc.StartedAt, doc.FinishedAt)
	}
	if doc.Endpoints != 8 || doc.Failure.Result.Promoted || !doc.Failure.Result.RolledBack || doc.Failure.Result.FailedRing != "canary" {
		t.Fatalf("failure %+v endpoints %d", doc.Failure.Result, doc.Endpoints)
	}
	if len(doc.Failure.Events) != 2 || doc.Failure.Events[0].Kind != "deploy" || doc.Failure.Events[1].Kind != "rollback" {
		t.Fatalf("failure events %+v", doc.Failure.Events)
	}
	if !doc.Healthy.Result.Promoted || len(doc.Healthy.Events) != 6 {
		t.Fatalf("healthy promoted=%v events=%d", doc.Healthy.Result.Promoted, len(doc.Healthy.Events))
	}
	for _, ev := range doc.Healthy.Events {
		if ev.At.IsZero() {
			t.Fatal("event missing time")
		}
	}
}
