package dataplatform

import (
	"encoding/json"
	"regexp"

	"github.com/SYProds/agent-governance/federation/subgraph"
)

// Resolver adapts the data platform's read API. It owns no data.
type Resolver struct {
	Read subgraph.Upstream
	// APIKey is the read API's X-API-Key (a reader key: no PII in this mart).
	APIKey string
	// TenantID is the one product tenant allowed to read company revenue.
	TenantID string
}

// revenueResponse is GET /v1/daily-revenue on the wire
// (real-time-data-platform dataplatform/api/main.py, mart_daily_revenue).
type revenueResponse struct {
	Rows []struct {
		OrderDate        string      `json:"order_date"`
		Currency         string      `json:"currency"`
		Orders           int64       `json:"orders"`
		CapturedRevenue  json.Number `json:"captured_revenue"`
		RefundedAmount   json.Number `json:"refunded_amount"`
		AvgOrderValue    json.Number `json:"avg_order_value"`
		FailedPayments   int64       `json:"failed_payments"`
		HighRiskPayments int64       `json:"high_risk_payments"`
	} `json:"rows"`
}

var currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)
