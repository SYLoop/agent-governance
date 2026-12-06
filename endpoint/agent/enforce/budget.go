package enforce

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Budget actions are the decision vocabulary of WP0.5 component 6.
// services/spend.Service.Decide returns allow, warn, or hold.
// This package does not price tokens or store a ledger.
const (
	BudgetAllow = "allow"
	BudgetWarn  = "warn"
	BudgetHold  = "hold"
)

// BudgetQuery is the pre-execution check sent to component 6.
// Field names match contracts/spend.DecisionQuery on the spend branch
// so POST /v1/decisions can decode it without an adapter.
type BudgetQuery struct {
	TenantID   string    `json:"tenant_id"`
	TeamID     string    `json:"team_id,omitempty"`
	UserID     string    `json:"user_id,omitempty"`
	EndpointID string    `json:"endpoint_id,omitempty"`
	HarnessID  string    `json:"harness_id,omitempty"`
	Model      string    `json:"model,omitempty"`
	Repo       string    `json:"repo,omitempty"`
	SessionID  string    `json:"session_id,omitempty"`
	At         time.Time `json:"at"`
}

// BudgetVerdict is the part of a spend Decision this gate acts on.
// Extra JSON fields from the spend service, such as per-budget rows, are ignored.
type BudgetVerdict struct {
	Action string `json:"action"`
	Reason string `json:"reason"`
}

// BudgetDecider is implemented by the spend service once it is deployed.
// A nil decider means no budget is configured. A configured decider that
// errors fails closed.
type BudgetDecider interface {
	Decide(ctx context.Context, q BudgetQuery) (BudgetVerdict, error)
}

// BudgetFunc adapts a function to BudgetDecider.
type BudgetFunc func(ctx context.Context, q BudgetQuery) (BudgetVerdict, error)

// Decide calls f.
func (f BudgetFunc) Decide(ctx context.Context, q BudgetQuery) (BudgetVerdict, error) {
	return f(ctx, q)
}

// HTTPBudget calls component 6's decision route.
// Endpoint is the full URL, for example http://127.0.0.1:8081/v1/decisions.
type HTTPBudget struct {
	Endpoint string
	Client   *http.Client
}

// Decide posts q and reads action and reason from the JSON body.
func (h HTTPBudget) Decide(ctx context.Context, q BudgetQuery) (BudgetVerdict, error) {
	if h.Endpoint == "" {
		return BudgetVerdict{}, fmt.Errorf("spend decision url is empty")
	}
	body, err := json.Marshal(q)
	if err != nil {
		return BudgetVerdict{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.Endpoint, bytes.NewReader(body))
	if err != nil {
		return BudgetVerdict{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	client := h.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return BudgetVerdict{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return BudgetVerdict{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return BudgetVerdict{}, fmt.Errorf("spend decision status %d", resp.StatusCode)
	}
	var verdict BudgetVerdict
	if err := json.Unmarshal(raw, &verdict); err != nil {
		return BudgetVerdict{}, err
	}
	return verdict, nil
}
