package policy

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/yansigit/agent-governance/ops/rollout"
)

func at() time.Time {
	return time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC)
}

func members(n int, version, release string, hb time.Time) []Member {
	out := make([]Member, n)
	for i := range out {
		id := idAt(i)
		out[i] = Member{
			ID: id, Hostname: id, Version: version, Release: release,
			Since: hb, LastHeartbeat: hb,
		}
	}
	return out
}

func refresh(st State, now time.Time) State {
	for i := range st.Members {
		st.Members[i].LastHeartbeat = now
	}
	return st
}

func idAt(i int) string {
	return "rig-" + string(rune('0'+((i+1)/10))) + string(rune('0'+((i+1)%10)))
}

func doc() Document {
	return Document{
		Release: "6b.1", DesiredVersion: "1.1.0",
		HealthWindow: 30 * time.Second, PauseBetweenRings: 0,
		Rings: []rollout.Ring{
			{Name: "canary", IDs: []string{"rig-01"}},
			{Name: "25", Percent: 25},
			{Name: "100", Percent: 100},
		},
	}
}

func TestOneRingMatchesControlPlane(t *testing.T) {
	now := at()
	ms := members(4, "1.0.0", "prev", now)
	d := doc()
	d.Rings = d.Rings[:1]
	eps := make([]rollout.Endpoint, len(ms))
	for i, m := range ms {
		eps[i] = rollout.Endpoint{
			ID: m.ID, Hostname: m.Hostname, Version: m.Version, Release: m.Release,
			Since: m.Since, LastHeartbeat: m.LastHeartbeat,
		}
	}
	c, err := rollout.New(eps, d.HealthWindow, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Run(d.Release, d.DesiredVersion, d.Rings); err != nil {
		t.Fatal(err)
	}
	got, err := Step(now, d, State{Members: ms})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	for _, ep := range c.Inventory() {
		want[ep.ID] = ep.Version
	}
	for _, m := range got.Members {
		if m.Version != want[m.ID] {
			t.Fatalf("endpoint %s version %s, control plane %s", m.ID, m.Version, want[m.ID])
		}
	}
	ev := c.Events()
	if len(got.Events) < 1 || got.Events[0].Kind != ev[0].Kind || got.Events[0].Ring != ev[0].Ring {
		t.Fatalf("events %+v, control plane %+v", got.Events, ev)
	}
	if !got.Holding || got.HoldIndex != 0 {
		t.Fatalf("hold %+v index %d", got.Holding, got.HoldIndex)
	}
}

func TestRingsPromoteInControlPlaneOrder(t *testing.T) {
	now := at()
	d := doc()
	st := State{Members: members(8, "1.0.0", "prev", now)}
	var deployed []int
	for i := 0; i < 12; i++ {
		var err error
		st, err = Step(now, d, st)
		if err != nil {
			t.Fatal(err)
		}
		for _, ev := range st.Events {
			if ev.Kind == "deploy" {
				deployed = append(deployed, len(ev.Endpoints))
			}
		}
		if st.Phase == PhaseAvailable {
			break
		}
	}
	if st.Phase != PhaseAvailable {
		t.Fatalf("phase %s reason %s", st.Phase, st.Reason)
	}
	if len(deployed) != 3 || deployed[0] != 1 || deployed[1] != 2 || deployed[2] != 5 {
		t.Fatalf("ring sizes %v", deployed)
	}
	for _, m := range st.Members {
		if m.Version != "1.1.0" || m.Release != "6b.1" || m.Since != now {
			t.Fatalf("inventory %+v", m)
		}
	}
}

func TestFailedHealthRollsBackAndStops(t *testing.T) {
	now := at()
	d := doc()
	st := State{Members: members(4, "1.0.0", "prev", now)}
	var err error
	st, err = Step(now, d, st)
	if err != nil {
		t.Fatal(err)
	}
	if st.Members[0].Version != "1.1.0" {
		t.Fatalf("canary did not deploy: %+v", st.Members[0])
	}
	st.Members[0].LastHeartbeat = time.Time{}
	st, err = Step(now, d, st)
	if err != nil {
		t.Fatal(err)
	}
	if st.Phase != PhaseDegraded {
		t.Fatalf("phase %s reason %s", st.Phase, st.Reason)
	}
	for _, m := range st.Members {
		if m.Version != "1.0.0" || m.Release != "prev" {
			t.Fatalf("endpoint %s left on %s %s", m.ID, m.Version, m.Release)
		}
	}
	var sawRollback bool
	for _, ev := range st.Events {
		if ev.Kind == "rollback" && ev.Ring == "canary" {
			sawRollback = true
		}
		if ev.Kind == "deploy" && ev.Ring != "canary" {
			t.Fatalf("later ring deployed: %+v", ev)
		}
	}
	if !sawRollback {
		t.Fatalf("events %+v", st.Events)
	}
	st, err = Step(now, d, st)
	if err != nil {
		t.Fatal(err)
	}
	if st.Phase != PhaseDegraded || st.Members[1].Version != "1.0.0" {
		t.Fatalf("rollout continued: phase %s member %+v", st.Phase, st.Members[1])
	}
}

func TestPauseHoldsTheNextRing(t *testing.T) {
	now := at()
	d := doc()
	d.PauseBetweenRings = time.Minute
	st := State{Members: members(4, "1.0.0", "prev", now)}
	var err error
	st, err = Step(now, d, st)
	if err != nil {
		t.Fatal(err)
	}
	later := now.Add(30 * time.Second)
	st = refresh(st, later)
	st, err = Step(later, d, st)
	if err != nil {
		t.Fatal(err)
	}
	if st.Confirmed != 0 || st.Members[1].Version != "1.0.0" {
		t.Fatalf("second ring started during pause: confirmed %d %+v", st.Confirmed, st.Members)
	}
	later = now.Add(time.Minute)
	st = refresh(st, later)
	st, err = Step(later, d, st)
	if err != nil {
		t.Fatal(err)
	}
	if st.Confirmed != 1 || st.Holding {
		t.Fatalf("ring did not confirm after pause: %+v", st)
	}
	for _, ev := range st.Events {
		if ev.Kind == "deploy" {
			t.Fatalf("confirm step deployed %+v", ev)
		}
	}
}

func TestMidRolloutSpecChangeRecordsAbandon(t *testing.T) {
	now := at()
	d := doc()
	st := State{Members: members(4, "1.0.0", "prev", now)}
	var err error
	st, err = Step(now, d, st)
	if err != nil {
		t.Fatal(err)
	}
	d.DesiredVersion = "1.2.0"
	d.Release = "6b.2"
	st, err = Step(now, d, st)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Abandoned) != 1 || st.Abandoned[0].Version != "1.1.0" || st.Abandoned[0].Ring != "canary" {
		t.Fatalf("abandoned %+v", st.Abandoned)
	}
	if st.Abandoned[0].Reason == "" {
		t.Fatal("abandon reason empty")
	}
	if st.Members[0].Version != "1.2.0" {
		t.Fatalf("new spec did not win: %+v", st.Members[0])
	}
	if st.Members[1].Version != "1.0.0" {
		t.Fatalf("later ring of the old rollout moved: %+v", st.Members[1])
	}
}

func TestMissingHeartbeatDoesNotDeploy(t *testing.T) {
	now := at()
	d := doc()
	ms := members(2, "1.0.0", "prev", now)
	ms[0].LastHeartbeat = time.Time{}
	st, err := Step(now, d, State{Members: ms})
	if err != nil {
		t.Fatal(err)
	}
	if st.Phase != PhaseProgressing || st.Members[0].Version != "1.0.0" {
		t.Fatalf("phase %s member %+v", st.Phase, st.Members[0])
	}
}

func TestReadPolicyFromControlPlane(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method %s", r.Method)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"release":           "6b.1",
			"desiredVersion":    "1.1.0",
			"baselineVersion":   "1.0.0",
			"baselineRelease":   "6b.0",
			"healthWindow":      "30s",
			"pauseBetweenRings": "1m",
			"rings": []map[string]any{
				{"name": "canary", "ids": []string{"rig-01"}},
				{"name": "25", "percent": 25},
			},
		})
	}))
	defer srv.Close()
	got, err := Read(context.Background(), srv.Client(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if got.DesiredVersion != "1.1.0" || got.HealthWindow != 30*time.Second || got.PauseBetweenRings != time.Minute {
		t.Fatalf("document %+v", got)
	}
	if len(got.Rings) != 2 || got.Rings[0].Name != "canary" || got.Rings[1].Percent != 25 {
		t.Fatalf("rings %+v", got.Rings)
	}
}

func TestReadPolicyUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close()
	_, err := Read(context.Background(), srv.Client(), url)
	if err == nil {
		t.Fatal("expected control plane read to fail")
	}
}
