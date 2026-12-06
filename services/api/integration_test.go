//go:build integration

package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yansigit/agent-governance/services/api"
	"github.com/yansigit/agent-governance/services/policy/metrics"
	"github.com/yansigit/agent-governance/services/store"
)

var (
	adminDSN string
	appDSN   string
	db       *store.DB
)

func TestMain(m *testing.M) {
	adminDSN = os.Getenv("GOVERNANCE_TEST_DATABASE_URL")
	if adminDSN == "" {
		panic("GOVERNANCE_TEST_DATABASE_URL is required")
	}
	ctx := context.Background()
	var err error
	appDSN, err = store.PrepareAppRole(ctx, adminDSN)
	if err != nil {
		panic(err)
	}
	db, err = store.Open(ctx, appDSN)
	if err != nil {
		panic(err)
	}
	code := m.Run()
	db.Close()
	os.Exit(code)
}

func reset(t *testing.T) {
	t.Helper()
	if err := store.Truncate(context.Background(), adminDSN); err != nil {
		t.Fatal(err)
	}
}

type client struct {
	t      *testing.T
	srv    *httptest.Server
	tenant string
	actor  string
}

func newClient(t *testing.T, m *metrics.Metrics) *client {
	t.Helper()
	srv := httptest.NewServer(api.NewServer(db, m).Handler())
	t.Cleanup(srv.Close)
	return &client{t: t, srv: srv, actor: "ada"}
}

func (c *client) do(method, path string, body any, tenantOverride string) (int, []byte, http.Header) {
	c.t.Helper()
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			c.t.Fatal(err)
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.srv.URL+path, r)
	if err != nil {
		c.t.Fatal(err)
	}
	tenant := c.tenant
	if tenantOverride != "" {
		tenant = tenantOverride
	}
	if tenant != "" {
		req.Header.Set("X-Tenant-ID", tenant)
	}
	if c.actor != "" {
		req.Header.Set("X-Actor", c.actor)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	got, err := io.ReadAll(res.Body)
	if err != nil {
		c.t.Fatal(err)
	}
	return res.StatusCode, got, res.Header
}

func (c *client) must(method, path string, body any) []byte {
	c.t.Helper()
	status, got, _ := c.do(method, path, body, "")
	if status >= 300 {
		c.t.Fatalf("%s %s -> %d %s", method, path, status, got)
	}
	return got
}

func TestHTTPCrossTenantDenied(t *testing.T) {
	reset(t)
	m := metrics.New()
	c := newClient(t, m)
	var created struct {
		ID string `json:"id"`
	}
	raw := c.must(http.MethodPost, "/v1/tenants", map[string]any{"name": "Alpha", "plan": "oss"})
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatal(err)
	}
	c.tenant = created.ID
	var other struct {
		ID string `json:"id"`
	}
	status, body, _ := c.do(http.MethodPost, "/v1/tenants", map[string]any{"name": "Beta"}, "")
	if status != http.StatusCreated {
		t.Fatalf("create beta %d %s", status, body)
	}
	if err := json.Unmarshal(body, &other); err != nil {
		t.Fatal(err)
	}
	var ep struct {
		ID string `json:"id"`
	}
	raw = c.must(http.MethodPost, "/v1/tenants/"+c.tenant+"/endpoints", map[string]any{
		"hostname": "alpha-host", "os": "linux", "endpoint_version": "0.1.0",
	})
	if err := json.Unmarshal(raw, &ep); err != nil {
		t.Fatal(err)
	}
	status, body, _ = c.do(http.MethodGet, "/v1/tenants/"+other.ID+"/endpoints/"+ep.ID, nil, other.ID)
	if status != http.StatusNotFound {
		t.Fatalf("cross-tenant get status=%d body=%s", status, body)
	}
	status, body, _ = c.do(http.MethodGet, "/v1/tenants/"+other.ID+"/endpoints", nil, c.tenant)
	if status != http.StatusForbidden {
		t.Fatalf("mismatched header status=%d body=%s", status, body)
	}
	status, _, _ = c.do(http.MethodGet, "/v1/tenants/"+c.tenant+"/endpoints", nil, "-")
	if status != http.StatusForbidden && status != http.StatusUnauthorized {
		t.Fatalf("bad header status=%d", status)
	}
	// "-" is a non-empty mismatched header, so it is forbidden.
	if status != http.StatusForbidden {
		t.Fatalf("bad header status=%d, want 403", status)
	}
}

func TestHTTPEvaluateExportAndPropagation(t *testing.T) {
	reset(t)
	m := metrics.New()
	c := newClient(t, m)
	var tenant struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(c.must(http.MethodPost, "/v1/tenants", map[string]any{"name": "Fleet"}), &tenant); err != nil {
		t.Fatal(err)
	}
	c.tenant = tenant.ID
	var created struct {
		Policy struct {
			ID string `json:"id"`
		} `json:"policy"`
	}
	raw := c.must(http.MethodPost, "/v1/tenants/"+c.tenant+"/policies", map[string]any{
		"name":    "guard",
		"default": "allow",
		"rules": []map[string]string{
			{"effect": "deny", "command_class": "terraform-destroy"},
		},
		"budget_rules": map[string]any{"cap_usd": "10"},
	})
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatal(err)
	}
	var decision struct {
		Effect  string `json:"effect"`
		Version int    `json:"version"`
	}
	raw = c.must(http.MethodPost, "/v1/tenants/"+c.tenant+"/policies/"+created.Policy.ID+"/evaluate", map[string]any{
		"version": 1,
		"action":  map[string]string{"command_class": "terraform-destroy", "tool": "shell"},
	})
	if err := json.Unmarshal(raw, &decision); err != nil {
		t.Fatal(err)
	}
	if decision.Effect != "deny" || decision.Version != 1 {
		t.Fatalf("decision = %+v", decision)
	}

	n := 200
	if v := os.Getenv("PROPAGATION_N"); v != "" {
		parsed, err := strconv.Atoi(v)
		if err != nil || parsed < 1 {
			t.Fatal(err)
		}
		n = parsed
	}
	for i := 0; i < n; i++ {
		c.must(http.MethodPost, "/v1/tenants/"+c.tenant+"/endpoints", map[string]any{
			"hostname":         fmt.Sprintf("host-%04d", i),
			"os":               "linux",
			"endpoint_version": "0.1.0",
		})
	}
	var asg struct {
		ID string `json:"id"`
	}
	raw = c.must(http.MethodPost, "/v1/tenants/"+c.tenant+"/assignments", map[string]any{
		"policy_id": created.Policy.ID,
		"version":   1,
		"scope":     "tenant",
		"scope_id":  c.tenant,
	})
	if err := json.Unmarshal(raw, &asg); err != nil {
		t.Fatal(err)
	}
	pushStart := time.Now()
	var pushed struct {
		Receipts []struct {
			ID string `json:"id"`
		} `json:"receipts"`
		Pending int `json:"pending"`
	}
	raw = c.must(http.MethodPost, "/v1/tenants/"+c.tenant+"/assignments/"+asg.ID+"/push", nil)
	pushWall := time.Since(pushStart)
	if err := json.Unmarshal(raw, &pushed); err != nil {
		t.Fatal(err)
	}
	if len(pushed.Receipts) != n || pushed.Pending != n {
		t.Fatalf("push receipts=%d pending=%d want %d", len(pushed.Receipts), pushed.Pending, n)
	}
	seconds := make([]float64, 0, n)
	ackStart := time.Now()
	for _, receipt := range pushed.Receipts {
		var ack struct {
			Seconds float64 `json:"seconds"`
			First   bool    `json:"first"`
		}
		raw = c.must(http.MethodPost, "/v1/tenants/"+c.tenant+"/policy-acks", map[string]string{"push_id": receipt.ID})
		if err := json.Unmarshal(raw, &ack); err != nil {
			t.Fatal(err)
		}
		if !ack.First {
			t.Fatal("first ack was not first")
		}
		seconds = append(seconds, ack.Seconds)
	}
	ackWall := time.Since(ackStart)
	var prop struct {
		Pending int `json:"pending"`
		Acked   int `json:"acked"`
	}
	if err := json.Unmarshal(c.must(http.MethodGet, "/v1/tenants/"+c.tenant+"/propagation", nil), &prop); err != nil {
		t.Fatal(err)
	}
	if prop.Pending != 0 || prop.Acked != n {
		t.Fatalf("propagation = %+v", prop)
	}
	if m.Pending() != 0 || m.PropagationSamples() != uint64(n) {
		t.Fatalf("metrics pending=%v samples=%d", m.Pending(), m.PropagationSamples())
	}
	status, metricsBody, _ := c.do(http.MethodGet, "/metrics", nil, "")
	if status != http.StatusOK || !strings.Contains(string(metricsBody), "governance_policy_push_propagation_seconds") {
		t.Fatalf("metrics status=%d body=%s", status, metricsBody)
	}
	sort.Float64s(seconds)
	t.Logf("policy_push_propagation n=%d push_wall_ms=%.3f ack_wall_ms=%.3f prop_min_ms=%.3f prop_p50_ms=%.3f prop_p99_ms=%.3f prop_max_ms=%.3f pending_after_push=%d pending_after_ack=0 histogram_count=%d",
		n,
		float64(pushWall.Microseconds())/1000,
		float64(ackWall.Microseconds())/1000,
		seconds[0]*1000,
		percentile(seconds, 0.50)*1000,
		percentile(seconds, 0.99)*1000,
		seconds[len(seconds)-1]*1000,
		n,
		m.PropagationSamples(),
	)

	status, exportBody, header := c.do(http.MethodGet, "/v1/tenants/"+c.tenant+"/audit/export?format=jsonl", nil, "")
	if status != http.StatusOK {
		t.Fatalf("export %d %s", status, exportBody)
	}
	if header.Get("X-Audit-Chain-Head") == "" {
		t.Fatal("missing chain head header")
	}
	if !bytes.Contains(exportBody, []byte(`"type":"proof"`)) {
		t.Fatalf("export missing proof: %s", exportBody[:min(200, len(exportBody))])
	}
	verify := c.must(http.MethodGet, "/v1/tenants/"+c.tenant+"/audit/verify", nil)
	if !bytes.Contains(verify, []byte(`"ok":true`)) {
		t.Fatalf("verify = %s", verify)
	}
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Ceil(p*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}
