package console_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/yansigit/agent-governance/contracts/rbac"
)

func TestSpendRoundTripAgainstTheLedger(t *testing.T) {
	w := newWorld(t, nil)
	usage := map[string]any{
		"event_id": "usage-platform", "tenant_id": tenantA, "team_id": "platform",
		"user_id": "admin", "endpoint_id": endpointA, "harness_id": "grok",
		"model": "example-fast", "session_id": "sess-1", "input_tokens": 5000,
		"occurred_at": time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC),
		"metering":    "api_key",
	}
	raw, err := json.Marshal(usage)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.Post(w.spendURL+"/v1/usage", "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("usage %d %s", res.StatusCode, body)
	}
	admin := login(t, w.srv.URL, w.emails[rbac.Admin])
	status, body, _ := admin.do(http.MethodGet, "/api/spend", nil, nil)
	if status != http.StatusOK || !strings.Contains(string(body), `"connected":true`) || !strings.Contains(string(body), "grok") || !strings.Contains(string(body), "platform") || !strings.Contains(string(body), "0.005000") {
		t.Fatalf("spend %d %s", status, body)
	}
	status, body, _ = admin.do(http.MethodPost, "/api/spend/budgets", map[string]string{
		"scope": "team", "scope_id": "platform", "period": "month", "cap_usd": "10.00", "warn_percent": "80",
	}, nil)
	if status != http.StatusCreated || !strings.Contains(string(body), "10.000000") {
		t.Fatalf("create %d %s", status, body)
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &created); err != nil || created.ID == "" {
		t.Fatalf("budget id %s %v", body, err)
	}
	status, body, _ = admin.do(http.MethodPatch, "/api/spend/budgets/"+created.ID, map[string]string{
		"cap_usd": "12.50", "warn_percent": "70",
	}, nil)
	if status != http.StatusOK || !strings.Contains(string(body), "12.500000") || !strings.Contains(string(body), `"warn_percent":"70"`) {
		t.Fatalf("patch %d %s", status, body)
	}
	viewer := login(t, w.srv.URL, w.emails[rbac.Viewer])
	status, body, _ = viewer.do(http.MethodPost, "/api/spend/budgets", map[string]string{
		"scope": "team", "scope_id": "other", "cap_usd": "1.00",
	}, nil)
	if status != http.StatusForbidden || !strings.Contains(string(body), "spend.write") {
		t.Fatalf("viewer write %d %s", status, body)
	}
}

func TestPolicyFormStoresMCPAndModels(t *testing.T) {
	w := newWorld(t, nil)
	admin := login(t, w.srv.URL, w.emails[rbac.Admin])
	form := url.Values{}
	form.Set("csrf_token", admin.csrf)
	form.Set("default", "deny")
	form.Set("command_class", "sudo")
	form.Set("effect", "deny")
	form.Set("mcp_enabled", "true")
	form.Set("mcp_unknown_mode", "deny")
	form.Set("mcp_rug_pull_mode", "block")
	form.Set("mcp_command", "npx allowed-fs")
	form.Set("models_enabled", "true")
	form.Set("model_default", "deny")
	form.Set("model_harness", "grok")
	form.Set("model_pattern", "example-fast")
	form.Set("model_effect", "allow")
	req, err := http.NewRequest(http.MethodPost, w.srv.URL+"/policies/"+w.policyID+"/versions", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(admin.cookie)
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("save version %d", res.StatusCode)
	}
	status, body, _ := admin.do(http.MethodGet, "/policies/"+w.policyID, nil, nil)
	if status != http.StatusOK || !strings.Contains(string(body), "mcp-allowlist") || !strings.Contains(string(body), "npx allowed-fs") || !strings.Contains(string(body), "model-policy") || !strings.Contains(string(body), "example-fast") {
		t.Fatalf("policy page %d %s", status, body)
	}
	bad := url.Values{}
	bad.Set("csrf_token", admin.csrf)
	bad.Set("default", "deny")
	bad.Set("command_class", "sudo")
	bad.Set("effect", "deny")
	bad.Set("mcp_enabled", "true")
	bad.Set("mcp_command", "npx allowed-fs")
	bad.Set("mcp_url", "https://mcp.example")
	req, err = http.NewRequest(http.MethodPost, w.srv.URL+"/policies/"+w.policyID+"/versions", strings.NewReader(bad.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(admin.cookie)
	res, err = noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	buf, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusBadRequest || !strings.Contains(string(buf), "command class") {
		t.Fatalf("invalid mcp %d %s", res.StatusCode, buf)
	}
}

func TestAuditShowsEnforcementDecision(t *testing.T) {
	w := newWorld(t, nil)
	payload := []byte(`{"decisions":[{"effect":"blocked","reason":"unknown"},{"effect":"allowed","reason":"allow"}]}`)
	if err := w.mem.AppendAudit(t.Context(), tenantA, "admin@alpha.test", "policy.decide.mcp", w.policyID, payload, time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	admin := login(t, w.srv.URL, w.emails[rbac.Admin])
	status, body, _ := admin.do(http.MethodGet, "/api/audit?action=policy.decide.mcp", nil, nil)
	if status != http.StatusOK || !strings.Contains(string(body), `"decision":"blocked, allowed"`) || !strings.Contains(string(body), `"reason":"unknown, allow"`) {
		t.Fatalf("audit json %d %s", status, body)
	}
	status, body, _ = admin.do(http.MethodGet, "/audit?action=policy.decide.mcp", nil, nil)
	if status != http.StatusOK || !strings.Contains(string(body), "blocked, allowed") || !strings.Contains(string(body), "unknown, allow") {
		t.Fatalf("audit page %d %s", status, body)
	}
}

func TestKillConfirmCallsTheControlPlane(t *testing.T) {
	var hits int
	var gotTenant, gotActor string
	var gotBody map[string]string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/tenants/{tenantID}/kills", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Tenant-ID") != tenantA {
			http.Error(w, "tenant", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	})
	mux.HandleFunc("POST /v1/tenants/{tenantID}/kills", func(w http.ResponseWriter, r *http.Request) {
		hits++
		gotTenant = r.Header.Get("X-Tenant-ID")
		gotActor = r.Header.Get("X-Actor")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"k1","scope":"team","scope_id":"platform","reason":"stop the team"}`))
	})
	up := httptest.NewServer(mux)
	t.Cleanup(up.Close)
	w := newWorldAt(t, nil, true, up.URL)
	admin := login(t, w.srv.URL, w.emails[rbac.Admin])
	status, body, _ := admin.do(http.MethodPost, "/api/kill-switch", map[string]any{
		"engaged": true, "scope": "team", "scope_id": "platform", "reason": "stop the team",
	}, nil)
	if status != http.StatusBadRequest || !strings.Contains(string(body), "confirmation required") || hits != 0 {
		t.Fatalf("unconfirmed %d %s hits %d", status, body, hits)
	}
	status, body, _ = admin.do(http.MethodGet, "/kill-switch", nil, nil)
	if status != http.StatusOK || !strings.Contains(string(body), "No kill switch is engaged.") || !strings.Contains(string(body), "Review") {
		t.Fatalf("kill page %d %s", status, body)
	}
	form := url.Values{}
	form.Set("csrf_token", admin.csrf)
	form.Set("engaged", "true")
	form.Set("scope", "tenant")
	form.Set("reason", "stop the fleet")
	form.Set("review", "engage")
	req, err := http.NewRequest(http.MethodPost, w.srv.URL+"/kill-switch", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(admin.cookie)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.Contains(string(page), "Confirm engage of the fleet kill switch") || hits != 0 {
		t.Fatalf("review %d %s", res.StatusCode, page)
	}
	status, body, _ = admin.do(http.MethodPost, "/api/kill-switch", map[string]any{
		"engaged": true, "scope": "team", "scope_id": "platform", "reason": "stop the team", "confirmed": true,
	}, nil)
	if status != http.StatusOK || hits != 1 || gotTenant != tenantA || gotActor != "admin@alpha.test" || gotBody["scope"] != "team" || gotBody["scope_id"] != "platform" || gotBody["reason"] != "stop the team" {
		t.Fatalf("engage %d %s hits %d tenant %s actor %s body %#v", status, body, hits, gotTenant, gotActor, gotBody)
	}
	approver := login(t, w.srv.URL, w.emails[rbac.Approver])
	status, body, _ = approver.do(http.MethodPost, "/api/kill-switch", map[string]any{
		"engaged": true, "scope": "tenant", "confirmed": true,
	}, nil)
	if status != http.StatusForbidden || !strings.Contains(string(body), "killswitch.write") || hits != 1 {
		t.Fatalf("approver %d %s hits %d", status, body, hits)
	}
}
