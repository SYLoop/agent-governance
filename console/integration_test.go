//go:build integration

package console_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/yansigit/agent-governance/console"
	"github.com/yansigit/agent-governance/console/accounts"
	"github.com/yansigit/agent-governance/console/catalog"
	"github.com/yansigit/agent-governance/console/plane"
	"github.com/yansigit/agent-governance/contracts/rbac"
	"github.com/yansigit/agent-governance/contracts/registry"
	"github.com/yansigit/agent-governance/services/api"
	"github.com/yansigit/agent-governance/services/policy"
	spendapi "github.com/yansigit/agent-governance/services/spend"
	"github.com/yansigit/agent-governance/services/store"
	"golang.org/x/crypto/bcrypt"
)

var (
	adminDSN string
	db       *store.DB
	accDB    *accounts.Postgres
)

func TestMain(m *testing.M) {
	accounts.HashCost = bcrypt.MinCost
	adminDSN = os.Getenv("GOVERNANCE_TEST_DATABASE_URL")
	if adminDSN == "" {
		panic("GOVERNANCE_TEST_DATABASE_URL is required")
	}
	ctx := context.Background()
	appDSN, err := store.PrepareAppRole(ctx, adminDSN)
	if err != nil {
		panic(err)
	}
	if err := accounts.Migrate(ctx, adminDSN, store.AppRole); err != nil {
		panic(err)
	}
	db, err = store.Open(ctx, appDSN)
	if err != nil {
		panic(err)
	}
	accDB, err = accounts.Open(ctx, appDSN)
	if err != nil {
		panic(err)
	}
	code := m.Run()
	accDB.Close()
	db.Close()
	os.Exit(code)
}

func resetDB(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	if err := accDB.DeleteAll(ctx); err != nil {
		t.Fatal(err)
	}
	if err := store.Truncate(ctx, adminDSN); err != nil {
		t.Fatal(err)
	}
}

type pgWorld struct {
	base       string
	alpha      string
	beta       string
	endpointA  string
	endpointB  string
	policyID   string
	approval   string
	emails     map[rbac.Role]string
	cat        *catalog.Catalog
	spendURL   string
	controlURL string
}

func seedPG(t *testing.T) *pgWorld {
	t.Helper()
	return seedWorld(t, false)
}

func seedWorld(t *testing.T, control bool) *pgWorld {
	t.Helper()
	resetDB(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	alpha, err := db.CreateTenant(ctx, "seed", "Alpha", "oss", 30, now)
	if err != nil {
		t.Fatal(err)
	}
	beta, err := db.CreateTenant(ctx, "seed", "Beta", "oss", 30, now)
	if err != nil {
		t.Fatal(err)
	}
	emails := map[rbac.Role]string{
		rbac.Admin:    "admin@alpha.test",
		rbac.Approver: "approver@alpha.test",
		rbac.Viewer:   "viewer@alpha.test",
		rbac.Auditor:  "auditor@alpha.test",
	}
	for role, email := range emails {
		if _, err := accDB.Create(ctx, alpha.ID, email, string(role), loginFixture(), "idp-"+string(role)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := accDB.Create(ctx, beta.ID, "admin@beta.test", "admin", loginFixture(), ""); err != nil {
		t.Fatal(err)
	}
	epA, err := db.EnrollEndpoint(ctx, alpha.ID, "seed", registry.NewEndpoint{Hostname: "alpha-workstation", OS: "linux", EndpointVersion: "0.1.0", TeamID: "platform"}, now)
	if err != nil {
		t.Fatal(err)
	}
	epB, err := db.EnrollEndpoint(ctx, beta.ID, "seed", registry.NewEndpoint{Hostname: "beta-only-host", OS: "linux", EndpointVersion: "0.1.0"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ReportHarnesses(ctx, alpha.ID, "seed", epA.ID, []registry.HarnessInput{{
		Family: "grok", Version: "1.2.0", ConfigHash: "abc",
	}}, now); err != nil {
		t.Fatal(err)
	}
	pol, _, err := db.CreatePolicy(ctx, alpha.ID, "admin@alpha.test", "guard", policy.Document{
		Default: policy.EffectDeny,
		Rules:   []policy.Rule{{Effect: policy.EffectDeny, CommandClass: "terraform-destroy"}},
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	cat := catalog.New()
	hold, err := cat.Enqueue(catalog.Approval{
		TenantID: alpha.ID, Summary: "terraform destroy in prod", CommandClass: "terraform-destroy", Repo: "example/prod",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := cat.Ingest(alpha.ID, epA.ID, sampleReport("unlisted-fs")); err != nil {
		t.Fatal(err)
	}
	if err := cat.Ingest(beta.ID, epB.ID, sampleReport("beta-secret-mcp")); err != nil {
		t.Fatal(err)
	}
	var spendURL, controlURL string
	if control {
		// The console calls the ledger mounted on the control plane, the same
		// path Compose uses.
		spendURL, controlURL = startControlWithSpend(t, db)
	} else {
		spendURL = startSpend(t).URL
	}
	srv, err := console.New(console.Deps{
		Accounts: accDB, Plane: plane.NewPostgres(db), Catalog: cat,
		SpendURL: spendURL, ControlURL: controlURL,
		Now: func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return &pgWorld{
		base: ts.URL, alpha: alpha.ID, beta: beta.ID, endpointA: epA.ID, endpointB: epB.ID,
		policyID: pol.ID, approval: hold.ID, emails: emails, cat: cat,
		spendURL: spendURL, controlURL: controlURL,
	}
}

func startControlWithSpend(t *testing.T, db *store.DB) (string, string) {
	t.Helper()
	table, err := spendapi.ParsePricing([]byte(examplePricing))
	if err != nil {
		t.Fatal(err)
	}
	svc, err := spendapi.New(table, nil)
	if err != nil {
		t.Fatal(err)
	}
	apiSrv := api.NewServer(db, nil)
	apiSrv.Spend = spendapi.Handler(svc)
	ts := httptest.NewServer(apiSrv.Handler())
	t.Cleanup(ts.Close)
	return ts.URL, ts.URL
}

func TestIntegrationRoleMatrix(t *testing.T) {
	w := seedPG(t)
	exerciseRoles(t, w.base, w.emails, apiRoutes(w.endpointA, w.policyID, w.approval))
}

func TestIntegrationCrossTenantTamperAndExport(t *testing.T) {
	w := seedPG(t)
	alpha := login(t, w.base, w.emails[rbac.Admin])
	status, body, _ := alpha.do(http.MethodGet, "/api/inventory/endpoints", nil, nil)
	if status != http.StatusOK || !strings.Contains(string(body), "alpha-workstation") || strings.Contains(string(body), "beta-only-host") {
		t.Fatalf("inventory %d %s", status, body)
	}
	status, body, _ = alpha.do(http.MethodGet, "/api/mcp/servers", nil, nil)
	if status != http.StatusOK || strings.Contains(string(body), "beta-secret-mcp") || !strings.Contains(string(body), "unlisted-fs") {
		t.Fatalf("mcp %d %s", status, body)
	}
	status, body, _ = alpha.do(http.MethodGet, "/api/inventory/endpoints", nil, map[string]string{"X-Tenant-ID": w.beta})
	if status != http.StatusForbidden || !strings.Contains(string(body), "tenant denied") {
		t.Fatalf("header %d %s", status, body)
	}
	status, body, _ = alpha.do(http.MethodGet, "/api/inventory/endpoints/"+w.endpointB+"/harnesses", nil, nil)
	if status != http.StatusNotFound || strings.Contains(string(body), "beta-only-host") {
		t.Fatalf("other harness %d %s", status, body)
	}
	beta := login(t, w.base, "admin@beta.test")
	status, body, _ = beta.do(http.MethodGet, "/api/policies/"+w.policyID, nil, nil)
	if status != http.StatusNotFound || strings.Contains(string(body), "terraform-destroy") {
		t.Fatalf("beta policy %d %s", status, body)
	}

	auditor := login(t, w.base, w.emails[rbac.Auditor])
	status, body, hdr := auditor.do(http.MethodPost, "/api/audit/export?format=csv", map[string]bool{}, nil)
	if status != http.StatusOK || !strings.Contains(hdr.Get("Content-Type"), "text/csv") {
		t.Fatalf("export %d %s", status, body)
	}
	if strings.Contains(string(body), w.beta) || strings.Contains(string(body), "beta-only-host") {
		t.Fatalf("export leaked beta:\n%s", body)
	}
	if !strings.Contains(string(body), "alpha-workstation") && !strings.Contains(string(body), "policy.create") {
		t.Fatalf("export missing alpha rows:\n%s", body)
	}
	status, body, _ = auditor.do(http.MethodPost, "/api/audit/verify", map[string]bool{}, nil)
	if status != http.StatusOK || !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("verify %d %s", status, body)
	}

	breakChain(t, w.alpha)
	status, body, _ = auditor.do(http.MethodPost, "/api/audit/verify", map[string]bool{}, nil)
	if status != http.StatusConflict || !strings.Contains(string(body), "audit chain tampered") {
		t.Fatalf("tampered %d %s", status, body)
	}
	status, body, _ = beta.do(http.MethodPost, "/api/audit/verify", map[string]bool{}, nil)
	if status != http.StatusOK {
		t.Fatalf("beta chain should still verify: %d %s", status, body)
	}
}

func TestIntegrationHTMLShowsTamper(t *testing.T) {
	w := seedPG(t)
	auditor := login(t, w.base, w.emails[rbac.Auditor])
	page := htmlGet(t, auditor, "/audit")
	if !strings.Contains(page, "Audit") {
		t.Fatalf("audit page missing: %s", page)
	}
	status, body := htmlPost(t, w.base, auditor, "/audit/verify", "csrf_token="+auditor.csrf)
	if status != http.StatusOK || !strings.Contains(body, "Chain verified") {
		t.Fatalf("html verify %d %s", status, body)
	}
	breakChain(t, w.alpha)
	status, body = htmlPost(t, w.base, auditor, "/audit/verify", "csrf_token="+auditor.csrf)
	if status != http.StatusConflict || !strings.Contains(body, "Verification failed") {
		t.Fatalf("html tamper %d %s", status, body)
	}
}

func TestIntegrationConsoleDrivesRealServices(t *testing.T) {
	w := seedWorld(t, true)
	usage := map[string]any{
		"event_id": "usage-platform", "tenant_id": w.alpha, "team_id": "platform",
		"user_id": "admin", "endpoint_id": w.endpointA, "harness_id": "grok",
		"model": "example-fast", "session_id": "sess-1", "input_tokens": 5000,
		"occurred_at": "2026-12-06T12:00:00Z", "metering": "api_key",
	}
	postUpstream(t, w.spendURL+"/v1/usage", usage, nil)
	admin := login(t, w.base, w.emails[rbac.Admin])
	status, body, _ := admin.do(http.MethodGet, "/api/spend", nil, nil)
	if status != http.StatusOK || !strings.Contains(string(body), "grok") || !strings.Contains(string(body), "platform") || !strings.Contains(string(body), "0.005000") {
		t.Fatalf("spend %d %s", status, body)
	}
	status, body, _ = admin.do(http.MethodPost, "/api/spend/budgets", map[string]string{
		"scope": "team", "scope_id": "platform", "period": "month", "cap_usd": "10.00", "warn_percent": "80",
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("budget %d %s", status, body)
	}
	var budget struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &budget); err != nil || budget.ID == "" {
		t.Fatalf("budget id %s", body)
	}
	status, body, _ = admin.do(http.MethodPatch, "/api/spend/budgets/"+budget.ID, map[string]string{
		"cap_usd": "12.50", "warn_percent": "70",
	}, nil)
	if status != http.StatusOK || !strings.Contains(string(body), "12.500000") {
		t.Fatalf("patch %d %s", status, body)
	}

	status, body, _ = admin.do(http.MethodPost, "/api/policies/"+w.policyID+"/versions", map[string]any{
		"default": "deny",
		"rules":   []map[string]string{{"effect": "deny", "command_class": "sudo"}},
		"mcp": map[string]any{
			"unknown_mode": "deny", "rug_pull_mode": "block",
			"servers": []map[string]string{{"command": "npx allowed-fs", "name": "allowed-fs"}},
		},
		"models": map[string]any{
			"default": "deny",
			"rules":   []map[string]string{{"harness": "grok", "model": "example-fast", "effect": "allow"}},
		},
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("version %d %s", status, body)
	}
	page := htmlGet(t, admin, "/policies/"+w.policyID)
	if !strings.Contains(page, "npx allowed-fs") || !strings.Contains(page, "example-fast") || !strings.Contains(page, "mcp-allowlist") {
		t.Fatalf("policy page missing allowlist:\n%s", page)
	}

	decision := postUpstream(t, w.controlURL+"/v1/tenants/"+w.alpha+"/policies/"+w.policyID+"/decisions/mcp", map[string]any{
		"version": 0,
		"servers": []map[string]string{
			{"name": "allowed", "transport": "stdio", "command_or_url": "npx allowed-fs"},
			{"name": "other", "transport": "stdio", "command_or_url": "npx unknown-tool"},
		},
	}, map[string]string{"X-Tenant-ID": w.alpha, "X-Actor": w.emails[rbac.Admin]})
	if !strings.Contains(decision, "allowed") || !strings.Contains(decision, "blocked") {
		t.Fatalf("decision %s", decision)
	}
	status, body, _ = admin.do(http.MethodGet, "/api/audit?action=policy.decide.mcp", nil, nil)
	if status != http.StatusOK || !strings.Contains(string(body), "blocked") || !strings.Contains(string(body), "allowed") || !strings.Contains(string(body), "unknown") {
		t.Fatalf("audit %d %s", status, body)
	}

	status, body, _ = admin.do(http.MethodPost, "/api/kill-switch", map[string]any{
		"engaged": true, "scope": "team", "scope_id": "platform", "reason": "stop the team",
	}, nil)
	if status != http.StatusBadRequest || !strings.Contains(string(body), "confirmation required") {
		t.Fatalf("unconfirmed %d %s", status, body)
	}
	kills := postUpstream(t, w.controlURL+"/v1/tenants/"+w.alpha+"/kills", nil, map[string]string{"X-Tenant-ID": w.alpha})
	if kills != "[]\n" && kills != "[]" {
		t.Fatalf("kill leaked before confirm: %s", kills)
	}
	for _, scope := range []struct{ scope, id string }{
		{"team", "platform"},
		{"endpoint", w.endpointA},
		{"tenant", ""},
	} {
		status, body, _ = admin.do(http.MethodPost, "/api/kill-switch", map[string]any{
			"engaged": true, "confirmed": true, "scope": scope.scope, "scope_id": scope.id, "reason": "stop " + scope.scope,
		}, nil)
		if status != http.StatusOK || !strings.Contains(string(body), `"engaged":true`) {
			t.Fatalf("engage %s %d %s", scope.scope, status, body)
		}
	}
	var snap struct {
		Commands []struct {
			ID         string  `json:"id"`
			ReleasedAt *string `json:"released_at"`
		} `json:"commands"`
	}
	status, body, _ = admin.do(http.MethodGet, "/api/kill-switch", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("list %d %s", status, body)
	}
	if err := json.Unmarshal(body, &snap); err != nil {
		t.Fatal(err)
	}
	released := 0
	for _, cmd := range snap.Commands {
		if cmd.ReleasedAt != nil {
			continue
		}
		status, body, _ = admin.do(http.MethodPost, "/api/kill-switch", map[string]any{
			"engaged": false, "confirmed": true, "id": cmd.ID,
		}, nil)
		if status != http.StatusOK {
			t.Fatalf("release %d %s", status, body)
		}
		released++
	}
	if released != 3 {
		t.Fatalf("released %d commands", released)
	}
	status, body, _ = admin.do(http.MethodGet, "/api/kill-switch", nil, nil)
	if status != http.StatusOK || strings.Contains(string(body), `"engaged":true`) {
		t.Fatalf("cleared %d %s", status, body)
	}

	approver := login(t, w.base, w.emails[rbac.Approver])
	status, body, _ = approver.do(http.MethodPost, "/api/spend/budgets", map[string]string{
		"scope": "team", "scope_id": "platform", "cap_usd": "1.00",
	}, nil)
	if status != http.StatusForbidden || !strings.Contains(string(body), "spend.write") {
		t.Fatalf("approver spend %d %s", status, body)
	}
	status, body, _ = approver.do(http.MethodPost, "/api/kill-switch", map[string]any{
		"engaged": true, "confirmed": true, "scope": "tenant", "reason": "no",
	}, nil)
	if status != http.StatusForbidden || !strings.Contains(string(body), "killswitch.write") {
		t.Fatalf("approver kill %d %s", status, body)
	}
}

func postUpstream(t *testing.T, endpoint string, payload any, hdr map[string]string) string {
	t.Helper()
	var rdr io.Reader
	method := http.MethodGet
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		rdr = bytes.NewReader(raw)
		method = http.MethodPost
	}
	req, err := http.NewRequest(method, endpoint, rdr)
	if err != nil {
		t.Fatal(err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	buf, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode >= 300 {
		t.Fatalf("%s %d %s", endpoint, res.StatusCode, buf)
	}
	return string(buf)
}

func htmlGet(t *testing.T, c *apiClient, path string) string {
	t.Helper()
	status, body, _ := c.do(http.MethodGet, path, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("GET %s %d %s", path, status, body)
	}
	return string(body)
}

func htmlPost(t *testing.T, base string, c *apiClient, path, form string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, base+path, strings.NewReader(form))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(c.cookie)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	buf, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(buf)
}

func breakChain(t *testing.T, tenantID string) {
	t.Helper()
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close(ctx) }()
	if _, err := admin.Exec(ctx, `ALTER TABLE audit_log DISABLE TRIGGER audit_log_append_only`); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = admin.Exec(ctx, `ALTER TABLE audit_log ENABLE TRIGGER audit_log_append_only`)
	}()
	tag, err := admin.Exec(ctx, `
		UPDATE audit_log SET payload_canon = '{"tampered":true}'
		WHERE tenant_id = $1 AND chain_seq = 1`, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	if tag.RowsAffected() != 1 {
		t.Fatalf("tamper rows = %d", tag.RowsAffected())
	}
}
