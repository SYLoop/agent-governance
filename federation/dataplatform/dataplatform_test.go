package dataplatform

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/SYProds/agent-governance/auth"
	"github.com/SYProds/agent-governance/federation/subgraph"
)

// fakeRead answers GET /v1/daily-revenue in the read API's shape and records the query.
func fakeRead(t *testing.T, query *string) *Resolver {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "kr" {
			http.Error(w, `{"detail":"invalid or missing X-API-Key"}`, http.StatusUnauthorized)
			return
		}
		*query = r.URL.RawQuery
		_, _ = w.Write([]byte(`{"role":"reader","rows":[{"order_date":"2026-12-09","currency":"CAD","orders":3,
			"captured_revenue":1234.50,"refunded_amount":0.10,"failed_payments":1,"high_risk_payments":2,"avg_order_value":411.5}]}`))
	}))
	t.Cleanup(srv.Close)
	return &Resolver{Read: subgraph.NewUpstream(srv.URL), APIKey: "kr", TenantID: "ops"}
}

func as(tenant string, roles ...string) context.Context {
	return auth.WithClaims(context.Background(), auth.Claims{Subject: "u", TenantID: tenant, Roles: roles})
}

func TestDailyRevenue(t *testing.T) {
	var query string
	r := &queryResolver{fakeRead(t, &query)}
	days, cad := int64(7), "CAD"
	rows, err := r.DailyRevenue(as("ops", "auditor"), &days, &cad)
	if err != nil || query != "currency=CAD&days=7" || len(rows) != 1 {
		t.Fatalf("%v %q %d", err, query, len(rows))
	}
	want := DailyRevenue{Date: "2026-12-09", Currency: "CAD", Orders: 3, CapturedRevenue: "1234.50", RefundedAmount: "0.10", AvgOrderValue: "411.5", FailedPayments: 1, HighRiskPayments: 2}
	if *rows[0] != want {
		t.Fatalf("row %+v", *rows[0])
	}
}

func TestDailyRevenueRefusals(t *testing.T) {
	var query string
	r := &queryResolver{fakeRead(t, &query)}
	bad := "cad"
	for name, ctx := range map[string]context.Context{
		"other tenant": as("t2", "admin"),
		"viewer":       as("ops", "viewer"),
	} {
		if _, err := r.DailyRevenue(ctx, nil, nil); err == nil {
			t.Errorf("%s: want FORBIDDEN", name)
		}
	}
	if _, err := r.DailyRevenue(as("ops", "admin"), nil, &bad); err == nil {
		t.Error("lower-case currency must be rejected")
	}
	unset := &queryResolver{&Resolver{Read: r.Read, APIKey: "kr"}}
	if _, err := unset.DailyRevenue(as("ops", "admin"), nil, nil); err == nil {
		t.Error("no operator tenant configured must fail closed")
	}
	if query != "" {
		t.Fatalf("refused calls reached the upstream: %q", query)
	}
}
