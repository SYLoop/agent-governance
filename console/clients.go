package console

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/yansigit/agent-governance/contracts/control"
	"github.com/yansigit/agent-governance/observability"
)

// errConfirmationRequired is returned when a kill mutation is missing its
// confirmation. The control plane is not called.
var errConfirmationRequired = errors.New("confirmation required")

// errUpstream means a configured spend or control-plane call failed.
var errUpstream = errors.New("upstream unavailable")

type upstreamFailure struct {
	Status int
	Detail string
}

func (e *upstreamFailure) Error() string {
	if e.Detail == "" {
		return fmt.Sprintf("upstream status %d", e.Status)
	}
	return e.Detail
}

func (e *upstreamFailure) Unwrap() error { return errUpstream }

// SpendBudget is one cap from POST/GET/PATCH /v1/budgets.
type SpendBudget struct {
	ID          string `json:"id"`
	TenantID    string `json:"tenant_id"`
	Scope       string `json:"scope"`
	ScopeID     string `json:"scope_id,omitempty"`
	Period      string `json:"period"`
	CapUSD      string `json:"cap_usd"`
	WarnPercent string `json:"warn_percent"`
}

// SpendRollup is one row from GET /v1/rollups.
type SpendRollup struct {
	Key             string `json:"key"`
	CostUSD         string `json:"cost_usd"`
	InputTokens     int64  `json:"input_tokens"`
	OutputTokens    int64  `json:"output_tokens"`
	UnmeteredEvents int64  `json:"unmetered_events"`
}

// SpendAPI is the spend service HTTP API.
type SpendAPI struct {
	Base string
	HTTP *http.Client
}

func newSpendAPI(base string) *SpendAPI {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		return nil
	}
	return &SpendAPI{Base: base, HTTP: &http.Client{Timeout: 10 * time.Second, Transport: observability.Transport("console", nil)}}
}

// Rollup calls GET /v1/rollups for one group.
func (c *SpendAPI) Rollup(ctx context.Context, tenantID, group string, from, to time.Time) ([]SpendRollup, error) {
	q := url.Values{}
	q.Set("tenant_id", tenantID)
	q.Set("group", group)
	q.Set("from", from.UTC().Format(time.RFC3339))
	q.Set("to", to.UTC().Format(time.RFC3339))
	var rows []SpendRollup
	if err := c.do(ctx, http.MethodGet, "/v1/rollups?"+q.Encode(), nil, &rows); err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []SpendRollup{}
	}
	return rows, nil
}

// ListBudgets calls GET /v1/budgets.
func (c *SpendAPI) ListBudgets(ctx context.Context, tenantID string) ([]SpendBudget, error) {
	q := url.Values{}
	q.Set("tenant_id", tenantID)
	var rows []SpendBudget
	if err := c.do(ctx, http.MethodGet, "/v1/budgets?"+q.Encode(), nil, &rows); err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []SpendBudget{}
	}
	return rows, nil
}

// CreateBudget calls POST /v1/budgets.
func (c *SpendAPI) CreateBudget(ctx context.Context, in SpendBudget) (SpendBudget, error) {
	var out SpendBudget
	err := c.do(ctx, http.MethodPost, "/v1/budgets", in, &out)
	return out, err
}

// UpdateBudget calls PATCH /v1/budgets/{id}.
func (c *SpendAPI) UpdateBudget(ctx context.Context, id string, in SpendBudget) (SpendBudget, error) {
	var out SpendBudget
	body := struct {
		TenantID    string `json:"tenant_id"`
		CapUSD      string `json:"cap_usd"`
		WarnPercent string `json:"warn_percent,omitempty"`
	}{TenantID: in.TenantID, CapUSD: in.CapUSD, WarnPercent: in.WarnPercent}
	err := c.do(ctx, http.MethodPatch, "/v1/budgets/"+url.PathEscape(id), body, &out)
	return out, err
}

func (c *SpendAPI) do(ctx context.Context, method, path string, in, out any) error {
	return doJSON(ctx, c.HTTP, c.Base+path, method, "", "", in, out)
}

// ControlAPI is the control-plane kill API.
type ControlAPI struct {
	Base string
	HTTP *http.Client
}

func newControlAPI(base string) *ControlAPI {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		return nil
	}
	return &ControlAPI{Base: base, HTTP: &http.Client{Timeout: 10 * time.Second, Transport: observability.Transport("console", nil)}}
}

// ListKills calls GET /v1/tenants/{tenant}/kills.
func (c *ControlAPI) ListKills(ctx context.Context, tenantID string) ([]control.Command, error) {
	var rows []control.Command
	path := "/v1/tenants/" + url.PathEscape(tenantID) + "/kills"
	if err := doJSON(ctx, c.HTTP, c.Base+path, http.MethodGet, tenantID, "", nil, &rows); err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []control.Command{}
	}
	return rows, nil
}

// Engage calls POST /v1/tenants/{tenant}/kills.
func (c *ControlAPI) Engage(ctx context.Context, tenantID, actor, scope, scopeID, reason string) (control.Command, error) {
	var out control.Command
	path := "/v1/tenants/" + url.PathEscape(tenantID) + "/kills"
	body := map[string]string{"scope": scope, "scope_id": scopeID, "reason": reason}
	err := doJSON(ctx, c.HTTP, c.Base+path, http.MethodPost, tenantID, actor, body, &out)
	return out, err
}

// Release calls POST /v1/tenants/{tenant}/kills/{id}/release.
func (c *ControlAPI) Release(ctx context.Context, tenantID, actor, id string) (control.Command, error) {
	var out control.Command
	path := "/v1/tenants/" + url.PathEscape(tenantID) + "/kills/" + url.PathEscape(id) + "/release"
	err := doJSON(ctx, c.HTTP, c.Base+path, http.MethodPost, tenantID, actor, map[string]any{}, &out)
	return out, err
}

func doJSON(ctx context.Context, client *http.Client, endpoint, method, tenantID, actor string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if tenantID != "" {
		req.Header.Set("X-Tenant-ID", tenantID)
	}
	if actor != "" {
		req.Header.Set("X-Actor", actor)
	}
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %s", errUpstream, err.Error())
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		return &upstreamFailure{Status: res.StatusCode, Detail: strings.TrimSpace(string(raw))}
	}
	if out == nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("%w: %s", errUpstream, err.Error())
	}
	return nil
}
