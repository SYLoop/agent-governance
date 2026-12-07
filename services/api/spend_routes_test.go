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

	res, err = http.Get(ts.URL + "/v1/budgets/" + created.ID + "?tenant_id=tenant-a")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("get budget status %d", res.StatusCode)
	}
	var got spend.Budget
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.ID != created.ID {
		t.Fatalf("id %s", got.ID)
	}
}

func TestMountedSpendUpdatesBudget(t *testing.T) {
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

	res, err := http.Post(ts.URL+"/v1/budgets", "application/json", bytes.NewBufferString(`{"tenant_id":"tenant-a","scope":"tenant","period":"month","cap_usd":"1.00","warn_percent":"80"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create status %d", res.StatusCode)
	}
	var created spend.Budget
	if err := json.NewDecoder(res.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}

	req, err := http.NewRequest(http.MethodPatch, ts.URL+"/v1/budgets/"+created.ID, bytes.NewBufferString(`{"tenant_id":"tenant-a","cap_usd":"2.50","warn_percent":"70"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("patch status %d", res.StatusCode)
	}
	var patched spend.Budget
	if err := json.NewDecoder(res.Body).Decode(&patched); err != nil {
		t.Fatal(err)
	}
	if patched.CapUSD != "2.500000" || patched.WarnPercent != "70" || patched.Scope != "tenant" {
		t.Fatalf("patched %+v", patched)
	}
}

func TestSpendForwardsBudgetPatch(t *testing.T) {
	var method, id string
	stub := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method = r.Method
		id = r.PathValue("id")
		w.WriteHeader(http.StatusNoContent)
	})
	srv := NewServer(nil, nil)
	srv.Spend = stub
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	req, err := http.NewRequest(http.MethodPatch, ts.URL+"/v1/budgets/bud-1", bytes.NewBufferString(`{"cap_usd":"2.00"}`))
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusNoContent || method != http.MethodPatch || id != "bud-1" {
		t.Fatalf("status %d method %s id %s", res.StatusCode, method, id)
	}

	health, err := http.Get(ts.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = health.Body.Close() }()
	if health.StatusCode != http.StatusOK || method != http.MethodPatch {
		t.Fatalf("health status %d reached spend method %s", health.StatusCode, method)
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
