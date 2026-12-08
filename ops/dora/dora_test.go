package dora

import (
	"encoding/json"
	"math"
	"os"
	"testing"
	"time"
)

func TestFormulas(t *testing.T) {
	ev := Events{
		Releases: []Release{
			{
				Version: "a", From: "aaaaaaaa", To: "bbbbbbbb", RecordedAt: "2026-12-01T01:00:00Z",
				Gates:   []Gate{{Name: "ci", Result: "success"}},
				Changes: []Change{{SHA: "bbbbbbbb", CommittedAt: "2026-12-01T00:00:00Z"}},
			},
			{
				Version: "b", From: "bbbbbbbb", To: "cccccccc", RecordedAt: "2026-12-02T00:00:00Z",
				Gates:   []Gate{{Name: "ci", Result: "success"}},
				Changes: []Change{{SHA: "cccccccc", CommittedAt: "2026-12-01T22:00:00Z"}},
			},
		},
		Failures:  []Failure{{Kind: "rollback", Release: "b", At: "2026-12-02T00:05:00Z"}},
		Incidents: []Incident{{ID: "i1", OpenedAt: "2026-12-02T01:00:00Z", RestoredAt: "2026-12-02T01:30:00Z"}},
	}
	rep, err := Compute(ev)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Deployments != 2 || rep.WindowSeconds != 23*time.Hour.Seconds() {
		t.Fatalf("window %+v", rep)
	}
	if rep.LeadTimeCount != 2 || rep.LeadTimeSeconds != (time.Hour.Seconds()+(2*time.Hour).Seconds())/2 {
		t.Fatalf("lead %+v", rep.Leads)
	}
	if rep.FailedReleases != 1 || rep.ChangeFailureRate != 0.5 {
		t.Fatalf("cfr %v %v", rep.FailedReleases, rep.ChangeFailureRate)
	}
	if !rep.MTTRComputed || rep.MTTRSeconds != (30*time.Minute).Seconds() {
		t.Fatalf("mttr computed=%v seconds=%v", rep.MTTRComputed, rep.MTTRSeconds)
	}
	if len(rep.Days) != 2 || rep.Days[0].Deployments != 1 || rep.Days[1].Deployments != 1 {
		t.Fatalf("days %+v", rep.Days)
	}
}

func TestProductHistoryReport(t *testing.T) {
	ev, err := Load("evidence/events.json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := Compute(ev)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("evidence/report.json")
	if err != nil {
		t.Fatal(err)
	}
	var have Report
	if err := json.Unmarshal(raw, &have); err != nil {
		t.Fatal(err)
	}
	if got.Deployments != 11 || have.Deployments != 11 {
		t.Fatalf("deployments computed=%d file=%d", got.Deployments, have.Deployments)
	}
	if got.FailedReleases != 0 || have.ChangeFailureRate != 0 {
		t.Fatalf("expected no change failures, got %+v file %+v", got.FailedReleases, have.ChangeFailureRate)
	}
	if got.MTTRComputed || have.MTTRComputed {
		t.Fatal("product history has no restored incidents; MTTR must not be computed")
	}
	if math.Abs(got.LeadTimeSeconds-have.LeadTimeSeconds) > 0 {
		t.Fatalf("lead computed %v file %v", got.LeadTimeSeconds, have.LeadTimeSeconds)
	}
	if math.Abs(got.DeploysPerDay-have.DeploysPerDay) > 0 {
		t.Fatalf("rate computed %v file %v", got.DeploysPerDay, have.DeploysPerDay)
	}
	if got.LeadTimeCount != 11 || len(got.Days) != 2 || got.Days[0].Deployments != 7 || got.Days[1].Deployments != 4 {
		t.Fatalf("leads %d days %+v", got.LeadTimeCount, got.Days)
	}
}
