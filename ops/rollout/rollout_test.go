package rollout

import (
	"testing"
	"time"
)

func fleet(n int, at time.Time) []Endpoint {
	out := make([]Endpoint, n)
	for i := range out {
		out[i] = Endpoint{
			ID:            string(rune('a'+i)) + "-id",
			Hostname:      "rig-0" + string(rune('1'+i)),
			Version:       "1.0.0",
			Release:       "prev",
			Since:         at,
			LastHeartbeat: at,
		}
	}
	return out
}

func TestCanaryFailureRollsBackAndStops(t *testing.T) {
	at := time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC)
	now := at
	clock := func() time.Time { return now }
	eps := fleet(8, at)
	c, err := New(eps, 30*time.Second, clock)
	if err != nil {
		t.Fatal(err)
	}
	canary := eps[0].ID
	c.AfterDeploy(func(ring string, ids []string) {
		if ring != "canary" {
			t.Fatalf("later ring %s ran after a failed canary", ring)
		}
		c.eps[ids[0]].LastHeartbeat = time.Time{}
	})
	res, err := c.Run("6b.1", "1.1.0", []Ring{
		{Name: "canary", IDs: []string{canary}},
		{Name: "25", Percent: 25},
		{Name: "100", Percent: 100},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Promoted || !res.RolledBack || res.FailedRing != "canary" {
		t.Fatalf("result %+v", res)
	}
	for _, ep := range c.Inventory() {
		if ep.Version != "1.0.0" || ep.Release != "prev" {
			t.Fatalf("endpoint %s left on %s %s", ep.Hostname, ep.Version, ep.Release)
		}
	}
	ev := c.Events()
	if len(ev) != 2 || ev[0].Kind != "deploy" || ev[1].Kind != "rollback" {
		t.Fatalf("events %+v", ev)
	}
	if len(ev[0].Endpoints) != 1 || ev[0].Endpoints[0] != canary {
		t.Fatalf("canary set %+v", ev[0].Endpoints)
	}
}

func TestHealthyRingsWiden(t *testing.T) {
	at := time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC)
	c, err := New(fleet(8, at), 30*time.Second, func() time.Time { return at })
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.Run("6b.1", "1.1.0", []Ring{
		{Name: "canary", IDs: []string{fleet(8, at)[0].ID}},
		{Name: "25", Percent: 25},
		{Name: "100", Percent: 100},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Promoted || res.RolledBack {
		t.Fatalf("result %+v", res)
	}
	var seen []int
	for _, ev := range c.Events() {
		if ev.Kind == "deploy" {
			seen = append(seen, len(ev.Endpoints))
		}
	}
	if len(seen) != 3 || seen[0] != 1 || seen[1] != 2 || seen[2] != 5 {
		t.Fatalf("ring sizes %v", seen)
	}
	for _, ep := range c.Inventory() {
		if ep.Version != "1.1.0" || ep.Release != "6b.1" {
			t.Fatalf("inventory %s %s", ep.Hostname, ep.Version)
		}
	}
}

func TestStaleHeartbeatBeforeDeployDoesNotPromote(t *testing.T) {
	at := time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC)
	eps := fleet(1, at.Add(-time.Minute))
	c, err := New(eps, 30*time.Second, func() time.Time { return at })
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.Run("6b.1", "1.1.0", []Ring{{Name: "canary", IDs: []string{eps[0].ID}}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.RolledBack || c.Inventory()[0].Version != "1.0.0" {
		t.Fatalf("result %+v version %s", res, c.Inventory()[0].Version)
	}
}
