// Package policy asks the control-plane rollout package what each endpoint
// should run. Ring membership, the heartbeat window, and rollback live in
// ops/rollout. This package schedules one ring step per call.
package policy

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/yansigit/agent-governance/ops/rollout"
)

const (
	// PhaseProgressing is a rollout that still has rings to run.
	PhaseProgressing = "Progressing"
	// PhaseAvailable means every ring is on the desired version.
	PhaseAvailable = "Available"
	// PhaseDegraded means a deployed ring failed its health gate.
	PhaseDegraded = "Degraded"
)

// Document is rollout policy owned by the control plane.
type Document struct {
	Release           string
	DesiredVersion    string
	BaselineVersion   string
	BaselineRelease   string
	HealthWindow      time.Duration
	PauseBetweenRings time.Duration
	Rings             []rollout.Ring
}

// Member is one endpoint the operator is executing against.
type Member struct {
	ID              string
	Hostname        string
	Version         string
	Release         string
	Since           time.Time
	LastHeartbeat   time.Time
	PreviousVersion string
	PreviousRelease string
	Ring            string
}

// Abandoned is a rollout the control plane replaced before it finished.
type Abandoned struct {
	Version string
	Release string
	Ring    string
	At      time.Time
	Reason  string
}

// RingView is one ring's execution record.
type RingView struct {
	Name      string
	Version   string
	Phase     string
	Since     time.Time
	Endpoints []string
}

// State is the execution cursor for one fleet. Step does not mutate the input.
type State struct {
	TargetVersion string
	Release       string
	Phase         string
	Reason        string
	Confirmed     int
	Holding       bool
	HoldIndex     int
	HoldUntil     time.Time
	Members       []Member
	Rings         []RingView
	Abandoned     []Abandoned
	Events        []rollout.Event
}

type documentJSON struct {
	Release           string     `json:"release"`
	DesiredVersion    string     `json:"desiredVersion"`
	BaselineVersion   string     `json:"baselineVersion"`
	BaselineRelease   string     `json:"baselineRelease"`
	HealthWindow      string     `json:"healthWindow"`
	PauseBetweenRings string     `json:"pauseBetweenRings"`
	Rings             []ringJSON `json:"rings"`
}

type ringJSON struct {
	Name    string   `json:"name"`
	IDs     []string `json:"ids"`
	Percent int      `json:"percent"`
}

// Step runs one control-plane decision: recheck the held ring, or deploy the next one.
func Step(now time.Time, doc Document, in State) (State, error) {
	if err := Validate(doc); err != nil {
		return State{}, err
	}
	state := clone(in)
	changed := state.TargetVersion != "" && (state.TargetVersion != doc.DesiredVersion || state.Release != doc.Release)
	if changed {
		if state.Phase == PhaseProgressing || state.Phase == PhaseDegraded {
			ring := ""
			if state.Holding && state.HoldIndex >= 0 && state.HoldIndex < len(state.Rings) {
				ring = state.Rings[state.HoldIndex].Name
			}
			state.Abandoned = append(state.Abandoned, Abandoned{
				Version: state.TargetVersion,
				Release: state.Release,
				Ring:    ring,
				At:      now,
				Reason:  "spec changed; new spec wins",
			})
		}
		state.Confirmed = 0
		state.Holding = false
		state.HoldIndex = 0
		state.HoldUntil = time.Time{}
		state.Rings = nil
		state.Phase = ""
		for i := range state.Members {
			state.Members[i].Ring = ""
			state.Members[i].PreviousVersion = ""
			state.Members[i].PreviousRelease = ""
		}
	}
	state.TargetVersion = doc.DesiredVersion
	state.Release = doc.Release
	if state.Phase == PhaseDegraded {
		state.Reason = "health gate failed"
		state.Events = nil
		return state, nil
	}
	alignRings(&state, doc)
	if state.Holding {
		return recheck(now, doc, state)
	}
	if state.Confirmed >= len(doc.Rings) {
		state.Phase = PhaseAvailable
		state.Reason = "all rings on desired version"
		state.Events = nil
		return state, nil
	}
	return deployNext(now, doc, state)
}

// Read fetches rollout policy from a control-plane URL.
func Read(ctx context.Context, client *http.Client, rawURL string) (Document, error) {
	if strings.TrimSpace(rawURL) == "" {
		return Document{}, fmt.Errorf("policy: control plane url is empty")
	}
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return Document{}, fmt.Errorf("policy: control plane request: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return Document{}, fmt.Errorf("policy: control plane unavailable: %w", err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()
	if resp.StatusCode != http.StatusOK {
		return Document{}, fmt.Errorf("policy: control plane status %s", resp.Status)
	}
	var body documentJSON
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return Document{}, fmt.Errorf("policy: control plane document: %w", err)
	}
	window, err := time.ParseDuration(body.HealthWindow)
	if err != nil {
		return Document{}, fmt.Errorf("policy: health window: %w", err)
	}
	pause, err := time.ParseDuration(body.PauseBetweenRings)
	if err != nil {
		return Document{}, fmt.Errorf("policy: pause: %w", err)
	}
	doc := Document{
		Release:           body.Release,
		DesiredVersion:    body.DesiredVersion,
		BaselineVersion:   body.BaselineVersion,
		BaselineRelease:   body.BaselineRelease,
		HealthWindow:      window,
		PauseBetweenRings: pause,
	}
	for _, ring := range body.Rings {
		doc.Rings = append(doc.Rings, rollout.Ring{
			Name:    ring.Name,
			IDs:     append([]string{}, ring.IDs...),
			Percent: ring.Percent,
		})
	}
	return doc, nil
}

// Validate checks that a control-plane document has the fields ops/rollout requires.
func Validate(doc Document) error {
	if strings.TrimSpace(doc.Release) == "" || strings.TrimSpace(doc.DesiredVersion) == "" || len(doc.Rings) == 0 {
		return fmt.Errorf("rollout: release, version, and rings are required")
	}
	if doc.HealthWindow <= 0 {
		return fmt.Errorf("rollout: health window must be positive")
	}
	if doc.PauseBetweenRings < 0 {
		return fmt.Errorf("policy: pause must not be negative")
	}
	return nil
}

func recheck(now time.Time, doc Document, state State) (State, error) {
	if state.HoldIndex < 0 || state.HoldIndex >= len(state.Rings) {
		return State{}, fmt.Errorf("policy: held ring %d is outside the policy", state.HoldIndex)
	}
	ring := state.Rings[state.HoldIndex]
	before := versions(state.Members)
	events, inv, res, err := call(now, doc, feed(state.Members, ring.Name, true), rollout.Ring{
		Name: ring.Name,
		IDs:  append([]string{}, ring.Endpoints...),
	})
	if err != nil {
		return State{}, err
	}
	apply(&state, inv, now, ring.Name, ring.Endpoints)
	if res.RolledBack {
		state.Events = events
		state.Phase = PhaseDegraded
		state.Reason = "health gate failed"
		state.Holding = false
		state.Rings[state.HoldIndex].Phase = "RolledBack"
		state.Rings[state.HoldIndex].Since = now
		return state, nil
	}
	if same(before, state.Members) {
		state.Events = withoutKind(events, "deploy")
	} else {
		state.Events = events
	}
	if now.Before(state.HoldUntil) {
		state.Phase = PhaseProgressing
		state.Reason = "pause between rings"
		return state, nil
	}
	state.Holding = false
	state.Rings[state.HoldIndex].Phase = "Live"
	state.Rings[state.HoldIndex].Version = doc.DesiredVersion
	state.Confirmed = state.HoldIndex + 1
	if state.Confirmed >= len(doc.Rings) {
		state.Phase = PhaseAvailable
		state.Reason = "all rings on desired version"
		return state, nil
	}
	state.Phase = PhaseProgressing
	state.Reason = "ring healthy"
	return state, nil
}

func deployNext(now time.Time, doc Document, state State) (State, error) {
	idx := state.Confirmed
	ring := doc.Rings[idx]
	before := versions(state.Members)
	events, inv, res, err := call(now, doc, feed(state.Members, "", false), ring)
	if err != nil {
		return State{}, err
	}
	deployed := endpointsOf(events, "deploy")
	apply(&state, inv, now, ring.Name, deployed)
	if res.RolledBack || same(before, state.Members) {
		state.Events = nil
		state.Phase = PhaseProgressing
		state.Reason = "health gate waiting"
		state.Holding = false
		return state, nil
	}
	state.Events = events
	state.Rings[idx].Phase = "Deployed"
	state.Rings[idx].Version = doc.DesiredVersion
	state.Rings[idx].Since = now
	state.Rings[idx].Endpoints = append([]string{}, deployed...)
	state.Holding = true
	state.HoldIndex = idx
	state.HoldUntil = now.Add(doc.PauseBetweenRings)
	state.Phase = PhaseProgressing
	state.Reason = "deployed ring"
	return state, nil
}

func call(now time.Time, doc Document, eps []rollout.Endpoint, ring rollout.Ring) ([]rollout.Event, []rollout.Endpoint, rollout.Result, error) {
	c, err := rollout.New(eps, doc.HealthWindow, func() time.Time { return now })
	if err != nil {
		return nil, nil, rollout.Result{}, err
	}
	res, err := c.Run(doc.Release, doc.DesiredVersion, []rollout.Ring{ring})
	if err != nil {
		return nil, nil, rollout.Result{}, err
	}
	return c.Events(), c.Inventory(), res, nil
}

func feed(members []Member, heldRing string, usePrevious bool) []rollout.Endpoint {
	out := make([]rollout.Endpoint, len(members))
	for i, m := range members {
		version, release := m.Version, m.Release
		if usePrevious && m.Ring == heldRing {
			version, release = m.PreviousVersion, m.PreviousRelease
		}
		out[i] = rollout.Endpoint{
			ID: m.ID, Hostname: m.Hostname, Version: version, Release: release,
			Since: m.Since, LastHeartbeat: m.LastHeartbeat,
		}
	}
	return out
}

func apply(state *State, inv []rollout.Endpoint, now time.Time, ring string, deployed []string) {
	inRing := map[string]struct{}{}
	for _, id := range deployed {
		inRing[id] = struct{}{}
	}
	byID := map[string]rollout.Endpoint{}
	for _, ep := range inv {
		byID[ep.ID] = ep
	}
	for i := range state.Members {
		m := &state.Members[i]
		ep, ok := byID[m.ID]
		if !ok {
			continue
		}
		if ep.Version != m.Version || ep.Release != m.Release {
			rollingBack := m.PreviousVersion != "" && ep.Version == m.PreviousVersion && ep.Release == m.PreviousRelease
			if !rollingBack {
				m.PreviousVersion = m.Version
				m.PreviousRelease = m.Release
			}
			m.Version = ep.Version
			m.Release = ep.Release
			m.Since = now
		}
		if _, ok := inRing[m.ID]; ok {
			m.Ring = ring
		}
	}
}

func alignRings(state *State, doc Document) {
	if len(state.Rings) == len(doc.Rings) {
		match := true
		for i := range doc.Rings {
			if state.Rings[i].Name != doc.Rings[i].Name {
				match = false
				break
			}
		}
		if match {
			return
		}
	}
	rings := make([]RingView, len(doc.Rings))
	for i, ring := range doc.Rings {
		rings[i] = RingView{Name: ring.Name, Phase: "Pending"}
	}
	state.Rings = rings
}

func clone(in State) State {
	out := in
	out.Members = append([]Member(nil), in.Members...)
	out.Rings = make([]RingView, len(in.Rings))
	for i := range in.Rings {
		out.Rings[i] = in.Rings[i]
		out.Rings[i].Endpoints = append([]string(nil), in.Rings[i].Endpoints...)
	}
	out.Abandoned = append([]Abandoned(nil), in.Abandoned...)
	out.Events = nil
	return out
}

func versions(members []Member) map[string]string {
	out := make(map[string]string, len(members))
	for _, m := range members {
		out[m.ID] = m.Version + "\x00" + m.Release
	}
	return out
}

func same(before map[string]string, members []Member) bool {
	if len(before) != len(members) {
		return false
	}
	for _, m := range members {
		if before[m.ID] != m.Version+"\x00"+m.Release {
			return false
		}
	}
	return true
}

func endpointsOf(events []rollout.Event, kind string) []string {
	for _, ev := range events {
		if ev.Kind == kind {
			return append([]string{}, ev.Endpoints...)
		}
	}
	return nil
}

func withoutKind(events []rollout.Event, kind string) []rollout.Event {
	var out []rollout.Event
	for _, ev := range events {
		if ev.Kind == kind {
			continue
		}
		out = append(out, ev)
	}
	return out
}
