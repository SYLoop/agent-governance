//go:build integration

package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	contract "github.com/SYLoop/agent-governance/contracts/spend"
	"github.com/SYLoop/agent-governance/services/api"
	"github.com/SYLoop/agent-governance/services/policy/metrics"
	"github.com/SYLoop/agent-governance/services/spend"
	"github.com/SYLoop/agent-governance/services/store"
)

func TestMountedSpendLedgerPersistsAcrossRestart(t *testing.T) {
	reset(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)
	tenant, err := db.CreateTenant(ctx, "ada", "Alpha", "oss", 30, at)
	if err != nil {
		t.Fatal(err)
	}
	table, err := spend.ExamplePricing()
	if err != nil {
		t.Fatal(err)
	}
	start := func() (*httptest.Server, *spend.Service) {
		svc, err := spend.NewWithStore(db, table, spend.NopEmitter{})
		if err != nil {
			t.Fatal(err)
		}
		srv := api.NewServer(db, metrics.New())
		srv.Spend = spend.Handler(svc)
		ts := httptest.NewServer(srv.Handler())
		t.Cleanup(ts.Close)
		return ts, svc
	}
	call := func(ts *httptest.Server, method, path string, body any, want int) []byte {
		t.Helper()
		var reader io.Reader
		if body != nil {
			raw, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			reader = bytes.NewReader(raw)
		}
		req, err := http.NewRequest(method, ts.URL+path, reader)
		if err != nil {
			t.Fatal(err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		raw, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != want {
			t.Fatalf("%s %s = %d %s", method, path, res.StatusCode, raw)
		}
		return raw
	}

	first, _ := start()
	var budget spend.Budget
	if err := json.Unmarshal(call(first, http.MethodPost, "/v1/budgets", map[string]any{
		"tenant_id": tenant.ID, "scope": "user", "scope_id": "user-1",
		"period": "month", "cap_usd": "0.01", "warn_percent": "80",
	}, http.StatusCreated), &budget); err != nil {
		t.Fatal(err)
	}
	call(first, http.MethodPost, "/v1/usage", contract.UsageEvent{
		EventID: "e1", TenantID: tenant.ID, UserID: "user-1", EndpointID: "ep-1",
		HarnessID: "claude-code", Model: "example-fast", SessionID: "sess-1",
		InputTokens: 10000, OccurredAt: at, Metering: contract.MeteringAPIKey,
	}, http.StatusOK)

	second, _ := start()
	var got spend.Budget
	if err := json.Unmarshal(call(second, http.MethodGet, "/v1/budgets/"+budget.ID+"?tenant_id="+tenant.ID, nil, http.StatusOK), &got); err != nil {
		t.Fatal(err)
	}
	if got.CapUSD != "0.010000" || got.Scope != "user" || got.ScopeID != "user-1" {
		t.Fatalf("budget after restart = %+v", got)
	}
	var dec contract.Decision
	if err := json.Unmarshal(call(second, http.MethodPost, "/v1/decisions", contract.DecisionQuery{
		TenantID: tenant.ID, UserID: "user-1", EndpointID: "ep-1",
		HarnessID: "claude-code", Model: "example-fast", SessionID: "sess-1", At: at,
	}, http.StatusOK), &dec); err != nil {
		t.Fatal(err)
	}
	if dec.Action != contract.DecisionHold || len(dec.Budgets) != 1 || dec.Budgets[0].SpendUSD != "0.010000" || dec.Budgets[0].HoldID == "" {
		t.Fatalf("decision after restart = %+v", dec)
	}
	if err := db.VerifyAudit(ctx, tenant.ID); err != nil {
		t.Fatal(err)
	}
	entries, err := db.ListAudit(ctx, tenant.ID, store.AuditFilter{Action: spend.ActionUsageRecorded, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("usage audit entries = %d", len(entries))
	}
}
