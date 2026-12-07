package spend_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	contract "github.com/yansigit/agent-governance/contracts/spend"
	"github.com/yansigit/agent-governance/services/spend"
)

func TestHTTPSpendFlow(t *testing.T) {
	rec := &recorder{}
	svc, err := spend.New(testTable(t), rec)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(spend.Handler(svc))
	t.Cleanup(srv.Close)
	client := srv.Client()

	body := postJSON(t, client, srv.URL+"/v1/budgets", map[string]string{
		"tenant_id":    "tenant-a",
		"scope":        "user",
		"scope_id":     "user-1",
		"period":       "month",
		"cap_usd":      "0.01",
		"warn_percent": "80",
	}, http.StatusCreated)
	var created spend.Budget
	decode(t, body, &created)
	if created.ID == "" || created.WarnPercent != "80" {
		t.Fatalf("budget %+v", created)
	}

	postUsage(t, client, srv.URL, "tenant-a", "u-7990", 7990, at(), false)
	dec := postDecision(t, client, srv.URL, "tenant-a", at())
	if dec.Action != contract.DecisionAllow {
		t.Fatalf("79.9 decision %+v", dec)
	}
	postUsage(t, client, srv.URL, "tenant-a", "u-10", 10, at(), false)
	dec = postDecision(t, client, srv.URL, "tenant-a", at())
	if dec.Action != contract.DecisionWarn || dec.Budgets[0].SpendUSD != "0.008000" {
		t.Fatalf("80 decision %+v", dec)
	}
	dup := postUsage(t, client, srv.URL, "tenant-a", "u-10", 10, at(), true)
	if !dup {
		t.Fatal("duplicate was applied")
	}
	conflictStatus := postRaw(t, client, srv.URL+"/v1/usage", usage("u-10", "tenant-a", 11, at()), 0)
	if conflictStatus != http.StatusConflict {
		t.Fatalf("conflict status %d", conflictStatus)
	}

	postUsage(t, client, srv.URL, "tenant-a", "u-rest", 2000, at(), false)
	dec = postDecision(t, client, srv.URL, "tenant-a", at())
	if dec.Action != contract.DecisionHold || dec.Budgets[0].HoldID == "" {
		t.Fatalf("100 decision %+v", dec)
	}

	ovBody := postJSON(t, client, srv.URL+"/v1/overrides", map[string]string{
		"tenant_id":  "tenant-a",
		"budget_id":  created.ID,
		"at":         at().Format(time.RFC3339),
		"granted_by": "admin-1",
		"note":       "period exception",
	}, http.StatusCreated)
	var ov spend.Override
	decode(t, ovBody, &ov)
	dec = postDecision(t, client, srv.URL, "tenant-a", at())
	if dec.Action != contract.DecisionAllow || dec.Reason != contract.ReasonOverride {
		t.Fatalf("override decision %+v", dec)
	}

	// Tenant B with the same event id and a full cap of its own is independent.
	postJSON(t, client, srv.URL+"/v1/budgets", map[string]string{
		"tenant_id": "tenant-b",
		"scope":     "tenant",
		"period":    "day",
		"cap_usd":   "0.01",
	}, http.StatusCreated)
	postUsage(t, client, srv.URL, "tenant-b", "u-10", 100, at(), false)
	decB := postDecision(t, client, srv.URL, "tenant-b", at())
	if decB.Action != contract.DecisionAllow || decB.Budgets[0].SpendUSD != "0.000100" {
		t.Fatalf("tenant b %+v", decB)
	}

	listedBody := getOK(t, client, srv.URL+"/v1/budgets?tenant_id=tenant-b")
	var listed []spend.Budget
	decode(t, listedBody, &listed)
	if len(listed) != 1 || listed[0].TenantID != "tenant-b" {
		t.Fatalf("list %+v", listed)
	}

	rollBody := getOK(t, client, srv.URL+"/v1/rollups?tenant_id=tenant-a&group=user&from=2026-12-01T00:00:00Z&to=2027-01-01T00:00:00Z")
	var rows []spend.RollupRow
	decode(t, rollBody, &rows)
	if len(rows) != 1 || rows[0].InputTokens != 10000 {
		t.Fatalf("rollup %+v", rows)
	}

	feb := time.Date(2027, 2, 3, 12, 0, 0, 0, time.UTC)
	decFeb := postDecision(t, client, srv.URL, "tenant-a", feb)
	if decFeb.Action != contract.DecisionAllow || decFeb.Budgets[0].SpendUSD != "0.000000" {
		t.Fatalf("rollover %+v", decFeb)
	}
	if rec.count(spend.ActionPeriodReset) < 1 {
		t.Fatal("http rollover did not emit a reset")
	}
}

func TestHTTPConcurrentTenants(t *testing.T) {
	svc, err := spend.New(testTable(t), spend.NopEmitter{})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(spend.Handler(svc))
	t.Cleanup(srv.Close)
	client := srv.Client()
	for _, tenant := range []string{"tenant-a", "tenant-b"} {
		postJSON(t, client, srv.URL+"/v1/budgets", map[string]string{
			"tenant_id": tenant,
			"scope":     "user",
			"scope_id":  "user-1",
			"period":    "month",
			"cap_usd":   "1.00",
		}, http.StatusCreated)
	}
	var wg sync.WaitGroup
	errCh := make(chan error, 40)
	for i := 0; i < 20; i++ {
		for _, tenant := range []string{"tenant-a", "tenant-b"} {
			wg.Add(1)
			go func(tenant string, i int) {
				defer wg.Done()
				ev := usage(fmt.Sprintf("%s-%d", tenant, i), tenant, 3, at())
				var buf bytes.Buffer
				if err := json.NewEncoder(&buf).Encode(ev); err != nil {
					errCh <- err
					return
				}
				res, err := client.Post(srv.URL+"/v1/usage", "application/json", &buf)
				if err != nil {
					errCh <- err
					return
				}
				defer func() { _ = res.Body.Close() }()
				_, _ = io.Copy(io.Discard, res.Body)
				if res.StatusCode != http.StatusOK {
					errCh <- errStatus(tenant, res.StatusCode)
				}
			}(tenant, i)
		}
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
	for _, tenant := range []string{"tenant-a", "tenant-b"} {
		dec := postDecision(t, client, srv.URL, tenant, at())
		if dec.Budgets[0].SpendUSD != "0.000060" {
			t.Fatalf("%s spend %s", tenant, dec.Budgets[0].SpendUSD)
		}
	}
}

func postUsage(t *testing.T, client *http.Client, base, tenant, id string, tokens int64, when time.Time, wantDup bool) bool {
	t.Helper()
	res := postJSON(t, client, base+"/v1/usage", usage(id, tenant, tokens, when), http.StatusOK)
	var got spend.IngestResult
	decode(t, res, &got)
	if got.Duplicate != wantDup {
		t.Fatalf("duplicate=%v want %v", got.Duplicate, wantDup)
	}
	return got.Duplicate
}

func postDecision(t *testing.T, client *http.Client, base, tenant string, when time.Time) contract.Decision {
	t.Helper()
	res := postJSON(t, client, base+"/v1/decisions", contract.DecisionQuery{
		TenantID:   tenant,
		UserID:     "user-1",
		EndpointID: "ep-1",
		HarnessID:  "claude-code",
		Model:      "example-fast",
		SessionID:  "sess-1",
		At:         when,
	}, http.StatusOK)
	var dec contract.Decision
	decode(t, res, &dec)
	return dec
}

func postJSON(t *testing.T, client *http.Client, url string, payload any, want int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(payload); err != nil {
		t.Fatal(err)
	}
	res, err := client.Post(url, "application/json", &buf)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != want {
		t.Fatalf("POST %s status %d body %s", url, res.StatusCode, b)
	}
	return b
}

func postRaw(t *testing.T, client *http.Client, url string, payload any, want int) int {
	t.Helper()
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(payload); err != nil {
		t.Fatal(err)
	}
	res, err := client.Post(url, "application/json", &buf)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	_, _ = io.Copy(io.Discard, res.Body)
	if want != 0 && res.StatusCode != want {
		t.Fatalf("status %d, want %d", res.StatusCode, want)
	}
	return res.StatusCode
}

func getOK(t *testing.T, client *http.Client, url string) []byte {
	t.Helper()
	res, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET %s status %d body %s", url, res.StatusCode, b)
	}
	return b
}

func TestHTTPUpdateBudget(t *testing.T) {
	svc, err := spend.New(testTable(t), spend.NopEmitter{})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(spend.Handler(svc))
	t.Cleanup(srv.Close)
	client := srv.Client()
	body := postJSON(t, client, srv.URL+"/v1/budgets", map[string]string{
		"tenant_id": "tenant-a",
		"scope":     "team",
		"scope_id":  "platform",
		"period":    "month",
		"cap_usd":   "5.00",
	}, http.StatusCreated)
	var created spend.Budget
	decode(t, body, &created)
	raw := patchJSON(t, client, srv.URL+"/v1/budgets/"+created.ID, map[string]string{
		"tenant_id":    "tenant-a",
		"cap_usd":      "12.50",
		"warn_percent": "70",
	}, http.StatusOK)
	var updated spend.Budget
	decode(t, raw, &updated)
	if updated.ID != created.ID || updated.CapUSD != "12.500000" || updated.WarnPercent != "70" || updated.ScopeID != "platform" {
		t.Fatalf("updated %+v", updated)
	}
	missing := patchJSON(t, client, srv.URL+"/v1/budgets/"+created.ID, map[string]string{
		"tenant_id": "tenant-b",
		"cap_usd":   "1.00",
	}, http.StatusNotFound)
	if !bytes.Contains(missing, []byte("not found")) && !bytes.Contains(missing, []byte("budget")) {
		t.Fatalf("other tenant body %s", missing)
	}
}

func patchJSON(t *testing.T, client *http.Client, url string, payload any, want int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(payload); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPatch, url, &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != want {
		t.Fatalf("PATCH %s status %d body %s", url, res.StatusCode, b)
	}
	return b
}

func decode(t *testing.T, b []byte, dest any) {
	t.Helper()
	if err := json.Unmarshal(b, dest); err != nil {
		t.Fatalf("decode %s: %v", b, err)
	}
}

type statusErr struct {
	tenant string
	status int
}

func (e statusErr) Error() string {
	return e.tenant + " status " + http.StatusText(e.status)
}

func errStatus(tenant string, status int) error {
	return statusErr{tenant: tenant, status: status}
}
