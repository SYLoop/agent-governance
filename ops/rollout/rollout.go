// Package rollout promotes a release through rings and rolls a ring back
// when an endpoint heartbeat is outside the health window.
package rollout

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Endpoint is one machine in the deployment inventory.
type Endpoint struct {
	ID            string    `json:"id"`
	Hostname      string    `json:"hostname"`
	Version       string    `json:"version"`
	Release       string    `json:"release"`
	Since         time.Time `json:"since"`
	LastHeartbeat time.Time `json:"last_heartbeat"`
}

// Ring is one promotion step. IDs selects those endpoints. Otherwise Percent
// selects that share of endpoints that are not yet on the target version.
type Ring struct {
	Name    string
	IDs     []string
	Percent int
}

// Event is one deploy, health pass, or rollback.
type Event struct {
	At        time.Time `json:"at"`
	Kind      string    `json:"kind"`
	Ring      string    `json:"ring"`
	Endpoints []string  `json:"endpoints"`
	Detail    string    `json:"detail"`
}

// Result is the outcome of one Run.
type Result struct {
	Promoted   bool   `json:"promoted"`
	RolledBack bool   `json:"rolled_back"`
	FailedRing string `json:"failed_ring,omitempty"`
}

// Controller holds the inventory for one rollout.
type Controller struct {
	eps    map[string]*Endpoint
	order  []string
	window time.Duration
	now    func() time.Time
	after  func(ring string, ids []string)
	events []Event
}

// New copies the inventory. now nil means time.Now.
func New(eps []Endpoint, window time.Duration, now func() time.Time) (*Controller, error) {
	if len(eps) == 0 {
		return nil, fmt.Errorf("rollout: no endpoints")
	}
	if window <= 0 {
		return nil, fmt.Errorf("rollout: health window must be positive")
	}
	if now == nil {
		now = time.Now
	}
	c := &Controller{eps: map[string]*Endpoint{}, window: window, now: now}
	for _, ep := range eps {
		if ep.ID == "" || ep.Hostname == "" {
			return nil, fmt.Errorf("rollout: endpoint id and hostname are required")
		}
		if _, ok := c.eps[ep.ID]; ok {
			return nil, fmt.Errorf("rollout: duplicate endpoint %s", ep.ID)
		}
		cp := ep
		c.eps[ep.ID] = &cp
		c.order = append(c.order, ep.ID)
	}
	sort.Slice(c.order, func(i, j int) bool {
		return c.eps[c.order[i]].Hostname < c.eps[c.order[j]].Hostname
	})
	return c, nil
}

// AfterDeploy runs after a ring is assigned and before the health check.
// The demo uses it to make a heartbeat stale.
func (c *Controller) AfterDeploy(fn func(ring string, ids []string)) {
	c.after = fn
}

// Stale clears heartbeats so the next health check fails those endpoints.
func (c *Controller) Stale(ids []string) {
	for _, id := range ids {
		if ep, ok := c.eps[id]; ok {
			ep.LastHeartbeat = time.Time{}
		}
	}
}

// Events returns the timeline in order.
func (c *Controller) Events() []Event {
	out := make([]Event, len(c.events))
	copy(out, c.events)
	return out
}

// Inventory returns endpoints in hostname order.
func (c *Controller) Inventory() []Endpoint {
	out := make([]Endpoint, 0, len(c.order))
	for _, id := range c.order {
		out = append(out, *c.eps[id])
	}
	return out
}

// Run deploys version to each ring. A heartbeat outside the window rolls that
// ring back to the versions it had before the ring and stops the rollout.
func (c *Controller) Run(release, version string, rings []Ring) (Result, error) {
	if strings.TrimSpace(release) == "" || strings.TrimSpace(version) == "" || len(rings) == 0 {
		return Result{}, fmt.Errorf("rollout: release, version, and rings are required")
	}
	var res Result
	for _, ring := range rings {
		ids, err := c.members(ring, version)
		if err != nil {
			return res, err
		}
		type prior struct{ version, release string }
		prev := map[string]prior{}
		for _, id := range ids {
			ep := c.eps[id]
			prev[id] = prior{ep.Version, ep.Release}
			ep.Version = version
			ep.Release = release
			ep.Since = c.now()
		}
		c.events = append(c.events, Event{
			At: c.now(), Kind: "deploy", Ring: ring.Name, Endpoints: append([]string{}, ids...), Detail: version,
		})
		if c.after != nil {
			c.after(ring.Name, ids)
		}
		var unhealthy []string
		for _, id := range ids {
			ep := c.eps[id]
			if ep.LastHeartbeat.IsZero() || c.now().Sub(ep.LastHeartbeat) > c.window {
				unhealthy = append(unhealthy, id)
			}
		}
		if len(unhealthy) > 0 {
			for _, id := range ids {
				ep := c.eps[id]
				ep.Version = prev[id].version
				ep.Release = prev[id].release
				ep.Since = c.now()
			}
			c.events = append(c.events, Event{
				At: c.now(), Kind: "rollback", Ring: ring.Name, Endpoints: append([]string{}, ids...),
				Detail: "unhealthy heartbeat: " + strings.Join(unhealthy, ","),
			})
			res.RolledBack = true
			res.FailedRing = ring.Name
			return res, nil
		}
		c.events = append(c.events, Event{
			At: c.now(), Kind: "healthy", Ring: ring.Name, Endpoints: append([]string{}, ids...),
			Detail: "heartbeats inside window",
		})
	}
	res.Promoted = true
	return res, nil
}

func (c *Controller) members(ring Ring, target string) ([]string, error) {
	if strings.TrimSpace(ring.Name) == "" {
		return nil, fmt.Errorf("rollout: ring name is required")
	}
	if len(ring.IDs) > 0 {
		var out []string
		for _, id := range ring.IDs {
			ep, ok := c.eps[id]
			if !ok {
				return nil, fmt.Errorf("rollout: unknown endpoint %s", id)
			}
			if ep.Version != target {
				out = append(out, id)
			}
		}
		if len(out) == 0 {
			return nil, fmt.Errorf("rollout: ring %s has no endpoints", ring.Name)
		}
		return out, nil
	}
	if ring.Percent < 1 || ring.Percent > 100 {
		return nil, fmt.Errorf("rollout: ring %s percent must be 1..100", ring.Name)
	}
	var remaining []string
	for _, id := range c.order {
		if c.eps[id].Version != target {
			remaining = append(remaining, id)
		}
	}
	n := (len(remaining)*ring.Percent + 99) / 100
	if n > len(remaining) {
		n = len(remaining)
	}
	if n == 0 {
		return nil, fmt.Errorf("rollout: ring %s has no endpoints", ring.Name)
	}
	return remaining[:n], nil
}
