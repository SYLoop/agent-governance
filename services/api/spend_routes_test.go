package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	contract "github.com/yansigit/agent-governance/contracts/spend"
	"github.com/yansigit/agent-governance/services/spend"
)

func TestSpendRoutesAreMountedWhenConfigured(t *testing.T) {
	table, err := spend.ParsePricing([]byte(`{"models":[{"model":"example-fast","input_usd_per_mtok":"1.00","output_usd_per_mtok":"2.00","cache_usd_per_mtok":"0.10"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	svc, err := spend.New(table, spend.NopEmitter{})
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(nil, nil)
	srv.Spend = spend.Handler(svc)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	body := bytes.NewBufferString(`{"tenant_id":"tenant-a","scope":"tenant","period":"month","cap_usd":"1.00","warn_percent":"80"}`)
	res, err := http.Post(ts.URL+"/v1/budgets", "application/json", body)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create budget status %d", res.StatusCode)
	}
	var created spend.Budget
	if err := json.NewDecoder(res.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if created.CapUSD != "1.000000" && created.CapUSD != "1.00" {
		t.Fatalf("cap %s", created.CapUSD)
	}

	decideBody := bytes.NewBufferString(`{"tenant_id":"tenant-a","at":"2026-12-07T00:00:00Z"}`)
	res, err = http.Post(ts.URL+"/v1/decisions", "application/json", decideBody)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("decide status %d", res.StatusCode)
	}
	var decision contract.Decision
	if err := json.NewDecoder(res.Body).Decode(&decision); err != nil {
		t.Fatal(err)
	}
	if decision.Action != contract.DecisionAllow {
		t.Fatalf("action %s", decision.Action)
	}
}

func TestSpendRoutesAreAbsentUntilMounted(t *testing.T) {
	ts := httptest.NewServer(NewServer(nil, nil).Handler())
	t.Cleanup(ts.Close)
	res, err := http.Post(ts.URL+"/v1/budgets", "application/json", bytes.NewBufferString(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("unmounted spend status %d", res.StatusCode)
	}
}
