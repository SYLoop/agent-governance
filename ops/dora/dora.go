// Package dora computes the four DORA metrics from release-ledger records,
// commit times, rollback and kill events, and incident open/resolve times.
package dora

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"time"
)

const day = 24 * time.Hour

// Gate matches a release-ledger gate.
type Gate struct {
	Name   string `json:"name"`
	Result string `json:"result"`
	Detail string `json:"detail,omitempty"`
}

// Change is one commit covered by a release.
type Change struct {
	SHA         string `json:"sha"`
	CommittedAt string `json:"committed_at"`
}

// Release is one ledger record plus the commits used for lead time.
// RecordedAt is the production-ring time. For a merge to main that is mergedAt.
type Release struct {
	Version    string   `json:"version"`
	From       string   `json:"from"`
	To         string   `json:"to"`
	RecordedAt string   `json:"recorded_at"`
	Gates      []Gate   `json:"gates"`
	Changes    []Change `json:"changes"`
}

// Failure is a rollback or a kill-switch activation for a release.
type Failure struct {
	Kind    string `json:"kind"`
	Release string `json:"release"`
	At      string `json:"at"`
}

// Incident is an open and, when restored, a resolve.
type Incident struct {
	ID         string `json:"id"`
	Release    string `json:"release,omitempty"`
	OpenedAt   string `json:"opened_at"`
	RestoredAt string `json:"restored_at,omitempty"`
}

// Events is the input stream.
type Events struct {
	Source    string     `json:"source,omitempty"`
	Releases  []Release  `json:"releases"`
	Failures  []Failure  `json:"failures"`
	Incidents []Incident `json:"incidents"`
}

// Lead is one release's lead time.
type Lead struct {
	Version string  `json:"version"`
	Seconds float64 `json:"seconds"`
}

// DayCount is deployments on one UTC day.
type DayCount struct {
	Day         string `json:"day"`
	Deployments int    `json:"deployments"`
}

// Report is the four metrics. MTTRComputed false means there was no restored
// incident; MTTRSeconds is then not a measurement.
type Report struct {
	Deployments       int        `json:"deployments"`
	WindowStart       string     `json:"window_start"`
	WindowEnd         string     `json:"window_end"`
	WindowSeconds     float64    `json:"window_seconds"`
	DeploysPerDay     float64    `json:"deploys_per_day"`
	LeadTimeSeconds   float64    `json:"lead_time_seconds"`
	LeadTimeCount     int        `json:"lead_time_count"`
	Leads             []Lead     `json:"leads"`
	FailedReleases    int        `json:"failed_releases"`
	ChangeFailureRate float64    `json:"change_failure_rate"`
	Incidents         int        `json:"incidents"`
	Restored          int        `json:"restored"`
	MTTRComputed      bool       `json:"mttr_computed"`
	MTTRSeconds       float64    `json:"mttr_seconds"`
	Days              []DayCount `json:"days"`
}

// Load reads an events file.
func Load(path string) (Events, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Events{}, err
	}
	var ev Events
	if err := json.Unmarshal(b, &ev); err != nil {
		return Events{}, err
	}
	return ev, nil
}

// Compute applies the definitions in docs/dora.md.
func Compute(ev Events) (Report, error) {
	if len(ev.Releases) == 0 {
		return Report{}, fmt.Errorf("dora: no releases")
	}
	type stamped struct {
		rel Release
		at  time.Time
	}
	rows := make([]stamped, 0, len(ev.Releases))
	seen := map[string]bool{}
	for _, rel := range ev.Releases {
		if rel.Version == "" {
			return Report{}, fmt.Errorf("dora: release version is empty")
		}
		if seen[rel.Version] {
			return Report{}, fmt.Errorf("dora: duplicate release %s", rel.Version)
		}
		seen[rel.Version] = true
		at, err := time.Parse(time.RFC3339, rel.RecordedAt)
		if err != nil {
			return Report{}, fmt.Errorf("dora: release %s recorded_at: %w", rel.Version, err)
		}
		rows = append(rows, stamped{rel, at.UTC()})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].at.Before(rows[j].at) })
	start, end := rows[0].at, rows[len(rows)-1].at
	window := end.Sub(start)
	rep := Report{
		Deployments:   len(rows),
		WindowStart:   start.Format(time.RFC3339),
		WindowEnd:     end.Format(time.RFC3339),
		WindowSeconds: window.Seconds(),
	}
	if window > 0 {
		rep.DeploysPerDay = float64(len(rows)) * day.Seconds() / window.Seconds()
	}
	var leadSum time.Duration
	days := map[string]int{}
	for _, row := range rows {
		days[row.at.Format("2006-01-02")]++
		if len(row.rel.Changes) == 0 {
			continue
		}
		earliest := time.Time{}
		for _, ch := range row.rel.Changes {
			ct, err := time.Parse(time.RFC3339, ch.CommittedAt)
			if err != nil {
				return Report{}, fmt.Errorf("dora: release %s change: %w", row.rel.Version, err)
			}
			ct = ct.UTC()
			if earliest.IsZero() || ct.Before(earliest) {
				earliest = ct
			}
		}
		if row.at.Before(earliest) {
			return Report{}, fmt.Errorf("dora: release %s deployed before its first commit", row.rel.Version)
		}
		d := row.at.Sub(earliest)
		leadSum += d
		rep.Leads = append(rep.Leads, Lead{Version: row.rel.Version, Seconds: d.Seconds()})
	}
	rep.LeadTimeCount = len(rep.Leads)
	if rep.LeadTimeCount > 0 {
		rep.LeadTimeSeconds = leadSum.Seconds() / float64(rep.LeadTimeCount)
	}
	failed := map[string]bool{}
	for _, f := range ev.Failures {
		if f.Kind != "rollback" && f.Kind != "kill" {
			return Report{}, fmt.Errorf("dora: failure kind %q", f.Kind)
		}
		if !seen[f.Release] {
			continue
		}
		if _, err := time.Parse(time.RFC3339, f.At); err != nil {
			return Report{}, fmt.Errorf("dora: failure at: %w", err)
		}
		failed[f.Release] = true
	}
	rep.FailedReleases = len(failed)
	rep.ChangeFailureRate = float64(rep.FailedReleases) / float64(rep.Deployments)
	var restoreSum time.Duration
	for _, inc := range ev.Incidents {
		opened, err := time.Parse(time.RFC3339, inc.OpenedAt)
		if err != nil {
			return Report{}, fmt.Errorf("dora: incident %s opened_at: %w", inc.ID, err)
		}
		rep.Incidents++
		if inc.RestoredAt == "" {
			continue
		}
		restored, err := time.Parse(time.RFC3339, inc.RestoredAt)
		if err != nil {
			return Report{}, fmt.Errorf("dora: incident %s restored_at: %w", inc.ID, err)
		}
		if restored.Before(opened) {
			return Report{}, fmt.Errorf("dora: incident %s restored before it opened", inc.ID)
		}
		restoreSum += restored.Sub(opened)
		rep.Restored++
	}
	if rep.Restored > 0 {
		rep.MTTRComputed = true
		rep.MTTRSeconds = restoreSum.Seconds() / float64(rep.Restored)
	}
	for day, n := range days {
		rep.Days = append(rep.Days, DayCount{Day: day, Deployments: n})
	}
	sort.Slice(rep.Days, func(i, j int) bool { return rep.Days[i].Day < rep.Days[j].Day })
	return rep, nil
}
