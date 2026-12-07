// Command loadgen measures the control plane through its HTTP API.
// It does not import the store or the policy engine.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Targets are regression floors for one API process and one local Postgres.
// The product design states no numeric SLO. It says a kill switch is
// effective in seconds, and that propagation times are published from
// measurement rather than promised. These floors sit under that language:
// a decision slower than a short local pause, a push or kill that is no
// longer "in seconds", or an audit chain that cannot absorb a small team's
// tool calls, fails the full run. The smoke ceilings are looser so a noisy
// CI runner still fails only when the path is broken.
type targets struct {
	DecisionP50Ms float64 `json:"decision_p50_ms"`
	DecisionP95Ms float64 `json:"decision_p95_ms"`
	DecisionP99Ms float64 `json:"decision_p99_ms"`
	PushMs        float64 `json:"push_ms"`
	AuditPerSec   float64 `json:"audit_per_sec"`
	KillP95Ms     float64 `json:"kill_p95_ms"`
}

func floors(mode string) targets {
	if mode == "smoke" {
		return targets{
			DecisionP50Ms: 500,
			DecisionP95Ms: 800,
			DecisionP99Ms: 1000,
			PushMs:        5000,
			AuditPerSec:   5,
			KillP95Ms:     3000,
		}
	}
	return targets{
		DecisionP50Ms: 25,
		DecisionP95Ms: 80,
		DecisionP99Ms: 150,
		PushMs:        3000,
		AuditPerSec:   40,
		KillP95Ms:     1000,
	}
}

type plan struct {
	decisionDuration time.Duration
	decisionWorkers  int
	endpoints        int
	auditDuration    time.Duration
	killSamples      int
}

func planFor(mode string) plan {
	if mode == "smoke" {
		return plan{
			decisionDuration: time.Second,
			decisionWorkers:  4,
			endpoints:        8,
			auditDuration:    time.Second,
			killSamples:      1,
		}
	}
	return plan{
		decisionDuration: 5 * time.Second,
		decisionWorkers:  20,
		endpoints:        50,
		auditDuration:    3 * time.Second,
		killSamples:      20,
	}
}

type result struct {
	Mode     string  `json:"mode"`
	Targets  targets `json:"targets"`
	Go       string  `json:"go"`
	OS       string  `json:"os"`
	Arch     string  `json:"arch"`
	CPU      int     `json:"cpu"`
	Decision struct {
		Requests int     `json:"requests"`
		Errors   int     `json:"errors"`
		P50Ms    float64 `json:"p50_ms"`
		P95Ms    float64 `json:"p95_ms"`
		P99Ms    float64 `json:"p99_ms"`
		Pass     bool    `json:"pass"`
	} `json:"decision"`
	Push struct {
		Endpoints int     `json:"endpoints"`
		Receipts  int     `json:"receipts"`
		PushMs    float64 `json:"push_ms"`
		AckMs     float64 `json:"ack_ms"`
		Pass      bool    `json:"pass"`
	} `json:"push"`
	Audit struct {
		Appends  int     `json:"appends"`
		Seconds  float64 `json:"seconds"`
		PerSec   float64 `json:"per_sec"`
		Verified bool    `json:"verified"`
		Pass     bool    `json:"pass"`
	} `json:"audit"`
	Kill struct {
		Samples int     `json:"samples"`
		P50Ms   float64 `json:"p50_ms"`
		P95Ms   float64 `json:"p95_ms"`
		P99Ms   float64 `json:"p99_ms"`
		Pass    bool    `json:"pass"`
	} `json:"kill"`
	Pass bool `json:"pass"`
}

func main() {
	base := flag.String("base", "", "control plane base URL")
	mode := flag.String("mode", "smoke", "smoke or full")
	outPath := flag.String("out", "", "JSON results path")
	flag.Parse()
	if *base == "" {
		fmt.Fprintln(os.Stderr, "-base is required")
		os.Exit(2)
	}
	if *mode != "smoke" && *mode != "full" {
		fmt.Fprintln(os.Stderr, "-mode must be smoke or full")
		os.Exit(2)
	}
	res, err := run(strings.TrimRight(*base, "/"), *mode)
	if err != nil {
		fmt.Fprintf(os.Stderr, "loadgen: %v\n", err)
		os.Exit(1)
	}
	raw, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "encode: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("%s\n", raw)
	if *outPath != "" {
		if err := os.WriteFile(*outPath, append(raw, '\n'), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "write results: %v\n", err)
			os.Exit(1)
		}
	}
	if !res.Pass {
		os.Exit(1)
	}
}

func run(base, mode string) (result, error) {
	floor := floors(mode)
	work := planFor(mode)
	c := &api{base: base, client: &http.Client{Timeout: 30 * time.Second}}
	var res result
	res.Mode = mode
	res.Targets = floor
	res.Go = runtime.Version()
	res.OS = runtime.GOOS
	res.Arch = runtime.GOARCH
	res.CPU = runtime.NumCPU()

	tenant, err := c.createTenant()
	if err != nil {
		return res, err
	}
	c.tenant = tenant
	policyID, err := c.createPolicy()
	if err != nil {
		return res, err
	}

	if err := measureDecision(c, policyID, work, floor, &res); err != nil {
		return res, err
	}
	if err := measurePush(c, policyID, work, floor, &res); err != nil {
		return res, err
	}
	if err := measureAudit(c, work, floor, &res); err != nil {
		return res, err
	}
	if err := measureKill(c, work, floor, &res); err != nil {
		return res, err
	}
	res.Pass = res.Decision.Pass && res.Push.Pass && res.Audit.Pass && res.Kill.Pass
	return res, nil
}

func measureDecision(c *api, policyID string, work plan, floor targets, res *result) error {
	var mu sync.Mutex
	var samples []float64
	errorsN := 0
	var wg sync.WaitGroup
	stop := time.Now().Add(work.decisionDuration)
	for i := 0; i < work.decisionWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for time.Now().Before(stop) {
				ms, err := c.evaluate(policyID)
				mu.Lock()
				if err != nil {
					errorsN++
				} else {
					samples = append(samples, ms)
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	res.Decision.Requests = len(samples)
	res.Decision.Errors = errorsN
	res.Decision.P50Ms = percentile(samples, 0.50)
	res.Decision.P95Ms = percentile(samples, 0.95)
	res.Decision.P99Ms = percentile(samples, 0.99)
	res.Decision.Pass = errorsN == 0 && len(samples) > 0 &&
		res.Decision.P50Ms <= floor.DecisionP50Ms &&
		res.Decision.P95Ms <= floor.DecisionP95Ms &&
		res.Decision.P99Ms <= floor.DecisionP99Ms
	return nil
}

func measurePush(c *api, policyID string, work plan, floor targets, res *result) error {
	for i := 0; i < work.endpoints; i++ {
		if _, err := c.createEndpoint(fmt.Sprintf("perf-%d", i)); err != nil {
			return err
		}
	}
	asg, err := c.assign(policyID)
	if err != nil {
		return err
	}
	start := time.Now()
	receipts, err := c.push(asg)
	pushMs := float64(time.Since(start).Microseconds()) / 1000
	if err != nil {
		return err
	}
	ackStart := time.Now()
	var wg sync.WaitGroup
	errCh := make(chan error, len(receipts))
	for _, id := range receipts {
		wg.Add(1)
		go func(pushID string) {
			defer wg.Done()
			if err := c.ack(pushID); err != nil {
				errCh <- err
			}
		}(id)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		return err
	}
	res.Push.Endpoints = work.endpoints
	res.Push.Receipts = len(receipts)
	res.Push.PushMs = pushMs
	res.Push.AckMs = float64(time.Since(ackStart).Microseconds()) / 1000
	res.Push.Pass = len(receipts) == work.endpoints && res.Push.PushMs <= floor.PushMs
	return nil
}

func measureAudit(c *api, work plan, floor targets, res *result) error {
	start := time.Now()
	n := 0
	for time.Since(start) < work.auditDuration {
		if err := c.appendAudit(n); err != nil {
			return err
		}
		n++
	}
	seconds := time.Since(start).Seconds()
	ok, err := c.verifyAudit()
	if err != nil {
		return err
	}
	res.Audit.Appends = n
	res.Audit.Seconds = seconds
	if seconds > 0 {
		res.Audit.PerSec = float64(n) / seconds
	}
	res.Audit.Verified = ok
	res.Audit.Pass = ok && n > 0 && res.Audit.PerSec >= floor.AuditPerSec
	return nil
}

func measureKill(c *api, work plan, floor targets, res *result) error {
	endpointID, err := c.createEndpoint("perf-kill")
	if err != nil {
		return err
	}
	samples := make([]float64, 0, work.killSamples)
	var killID string
	for i := 0; i < work.killSamples; i++ {
		if killID != "" {
			if err := c.releaseKill(killID); err != nil {
				return err
			}
		}
		type polled struct {
			blocks int
			err    error
		}
		done := make(chan polled, 1)
		go func() {
			n, err := c.control(endpointID)
			done <- polled{blocks: n, err: err}
		}()
		time.Sleep(200 * time.Millisecond)
		start := time.Now()
		id, err := c.engageKill(endpointID)
		if err != nil {
			return err
		}
		killID = id
		got := <-done
		ms := float64(time.Since(start).Microseconds()) / 1000
		if got.err != nil {
			return got.err
		}
		if got.blocks < 1 {
			return fmt.Errorf("kill poll returned no block")
		}
		samples = append(samples, ms)
	}
	if killID != "" {
		if err := c.releaseKill(killID); err != nil {
			return err
		}
	}
	res.Kill.Samples = len(samples)
	res.Kill.P50Ms = percentile(samples, 0.50)
	res.Kill.P95Ms = percentile(samples, 0.95)
	res.Kill.P99Ms = percentile(samples, 0.99)
	res.Kill.Pass = len(samples) == work.killSamples && res.Kill.P95Ms <= floor.KillP95Ms
	return nil
}

type api struct {
	base   string
	tenant string
	client *http.Client
}

func (c *api) createTenant() (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	if err := c.call(http.MethodPost, "/v1/tenants", map[string]any{
		"name": "perf", "plan": "oss", "retention_days": 30,
	}, &out, http.StatusCreated); err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", fmt.Errorf("tenant id missing")
	}
	return out.ID, nil
}

func (c *api) createPolicy() (string, error) {
	var out struct {
		Policy struct {
			ID string `json:"id"`
		} `json:"policy"`
	}
	body := map[string]any{
		"name":    "perf-guard",
		"default": "allow",
		"rules": []map[string]string{{
			"effect": "deny", "command_class": "terraform-destroy",
		}},
	}
	if err := c.call(http.MethodPost, "/v1/tenants/"+c.tenant+"/policies", body, &out, http.StatusCreated); err != nil {
		return "", err
	}
	if out.Policy.ID == "" {
		return "", fmt.Errorf("policy id missing")
	}
	return out.Policy.ID, nil
}

func (c *api) evaluate(policyID string) (float64, error) {
	start := time.Now()
	var out struct {
		Effect string `json:"effect"`
	}
	err := c.call(http.MethodPost, "/v1/tenants/"+c.tenant+"/policies/"+policyID+"/evaluate", map[string]any{
		"version": 0,
		"action":  map[string]string{"command_class": "terraform-destroy", "tool": "shell"},
	}, &out, http.StatusOK)
	ms := float64(time.Since(start).Microseconds()) / 1000
	if err != nil {
		return 0, err
	}
	if out.Effect != "deny" {
		return 0, fmt.Errorf("effect %s", out.Effect)
	}
	return ms, nil
}

func (c *api) createEndpoint(hostname string) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := c.call(http.MethodPost, "/v1/tenants/"+c.tenant+"/endpoints", map[string]string{
		"hostname": hostname, "os": "linux", "endpoint_version": "perf",
	}, &out, http.StatusCreated)
	if err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", fmt.Errorf("endpoint id missing")
	}
	return out.ID, nil
}

func (c *api) assign(policyID string) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := c.call(http.MethodPost, "/v1/tenants/"+c.tenant+"/assignments", map[string]any{
		"policy_id": policyID, "version": 1, "scope": "tenant", "scope_id": c.tenant,
	}, &out, http.StatusCreated)
	if err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", fmt.Errorf("assignment id missing")
	}
	return out.ID, nil
}

func (c *api) push(assignmentID string) ([]string, error) {
	var out struct {
		Receipts []struct {
			ID string `json:"id"`
		} `json:"receipts"`
	}
	err := c.call(http.MethodPost, "/v1/tenants/"+c.tenant+"/assignments/"+assignmentID+"/push", map[string]any{}, &out, http.StatusOK)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(out.Receipts))
	for _, rec := range out.Receipts {
		ids = append(ids, rec.ID)
	}
	return ids, nil
}

func (c *api) ack(pushID string) error {
	return c.call(http.MethodPost, "/v1/tenants/"+c.tenant+"/policy-acks", map[string]string{
		"push_id": pushID,
	}, nil, http.StatusOK)
}

func (c *api) appendAudit(n int) error {
	return c.call(http.MethodPost, "/v1/tenants/"+c.tenant+"/audit", map[string]any{
		"action":  "perf.append",
		"target":  "load",
		"payload": map[string]int{"n": n},
	}, nil, http.StatusCreated)
}

func (c *api) verifyAudit() (bool, error) {
	var out struct {
		OK bool `json:"ok"`
	}
	err := c.call(http.MethodGet, "/v1/tenants/"+c.tenant+"/audit/verify", nil, &out, http.StatusOK)
	if err != nil {
		return false, err
	}
	return out.OK, nil
}

func (c *api) control(endpointID string) (int, error) {
	poll := &http.Client{Timeout: 15 * time.Second}
	req, err := http.NewRequest(http.MethodGet, c.base+"/v1/tenants/"+c.tenant+"/endpoints/"+endpointID+"/control?wait_ms=4000", nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("X-Tenant-ID", c.tenant)
	req.Header.Set("X-Actor", "perf")
	res, err := poll.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return 0, err
	}
	if res.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("control status %d %s", res.StatusCode, bytes.TrimSpace(raw))
	}
	var view struct {
		Blocks []struct {
			CommandID string `json:"command_id"`
		} `json:"blocks"`
	}
	if err := json.Unmarshal(raw, &view); err != nil {
		return 0, err
	}
	return len(view.Blocks), nil
}

func (c *api) engageKill(endpointID string) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := c.call(http.MethodPost, "/v1/tenants/"+c.tenant+"/kills", map[string]string{
		"scope": "endpoint", "scope_id": endpointID, "reason": "perf",
	}, &out, http.StatusOK)
	if err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", fmt.Errorf("kill id missing")
	}
	return out.ID, nil
}

func (c *api) releaseKill(id string) error {
	return c.call(http.MethodPost, "/v1/tenants/"+c.tenant+"/kills/"+id+"/release", map[string]any{}, nil, http.StatusOK)
}

func (c *api) call(method, path string, body any, dest any, want int) error {
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.base+path, r)
	if err != nil {
		return err
	}
	if c.tenant != "" && path != "/v1/tenants" {
		req.Header.Set("X-Tenant-ID", c.tenant)
	}
	req.Header.Set("X-Actor", "perf")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode != want {
		return fmt.Errorf("%s %s status %d %s", method, path, res.StatusCode, bytes.TrimSpace(raw))
	}
	if dest != nil && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, dest); err != nil {
			return err
		}
	}
	return nil
}
