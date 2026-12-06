package enforce

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHTTPBudgetReadsDecisionShape(t *testing.T) {
	var got BudgetQuery
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/decisions" || r.Method != http.MethodPost {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		if err := json.Unmarshal(body, &got); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"action":"hold","reason":"cap_reached","budgets":[{"budget_id":"b1"}]}`))
	}))
	defer srv.Close()

	at := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	verdict, err := (HTTPBudget{Endpoint: srv.URL + "/v1/decisions"}).Decide(context.Background(), BudgetQuery{
		TenantID: "tenant-a", UserID: "user-a", HarnessID: "claude-code", At: at,
	})
	if err != nil {
		t.Fatal(err)
	}
	if verdict.Action != BudgetHold || verdict.Reason != "cap_reached" {
		t.Fatalf("verdict = %+v", verdict)
	}
	if got.TenantID != "tenant-a" || got.HarnessID != "claude-code" || !got.At.Equal(at) {
		t.Fatalf("query = %+v", got)
	}
}

func TestHTTPBudgetRejectsNonOK(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "no", http.StatusBadRequest)
	}))
	defer srv.Close()
	_, err := (HTTPBudget{Endpoint: srv.URL}).Decide(context.Background(), BudgetQuery{TenantID: "t", At: time.Now()})
	if err == nil {
		t.Fatal("expected error")
	}
}
