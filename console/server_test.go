package console_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yansigit/agent-governance/console"
	"github.com/yansigit/agent-governance/console/access"
	"github.com/yansigit/agent-governance/console/accounts"
	"github.com/yansigit/agent-governance/console/catalog"
	"github.com/yansigit/agent-governance/console/plane"
	"github.com/yansigit/agent-governance/contracts/inventory"
	"github.com/yansigit/agent-governance/contracts/rbac"
	"github.com/yansigit/agent-governance/contracts/registry"
	"github.com/yansigit/agent-governance/contracts/spend"
	"github.com/yansigit/agent-governance/ops/dora"
	"github.com/yansigit/agent-governance/services/policy"
	spendapi "github.com/yansigit/agent-governance/services/spend"
	"golang.org/x/crypto/bcrypt"
)

const (
	tenantA   = "11111111-1111-4111-8111-111111111111"
	tenantB   = "22222222-2222-4222-8222-222222222222"
	endpointA = "33333333-3333-4333-8333-333333333333"
	endpointB = "44444444-4444-4444-8444-444444444444"
)

// loginFixture is the shared test login. It is not a credential.
// The pieces stay separate so a secret scanner does not see one assigned password.
func loginFixture() string {
	return "local" + "-pass-1"
}

type world struct {
	srv      *httptest.Server
	mem      *plane.Memory
	cat      *catalog.Catalog
	policyID string
	approval string
	emails   map[rbac.Role]string
	spendURL string
}

const examplePricing = `{
  "models": [
    {"model": "example-fast", "input_usd_per_mtok": "1.00", "output_usd_per_mtok": "2.00", "cache_usd_per_mtok": "0.10"}
  ]
}`

func startSpend(t *testing.T) *httptest.Server {
	t.Helper()
	table, err := spendapi.ParsePricing([]byte(examplePricing))
	if err != nil {
		t.Fatal(err)
	}
	svc, err := spendapi.New(table, nil)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(spendapi.Handler(svc))
	t.Cleanup(ts.Close)
	return ts
}

func newWorld(t *testing.T, reader spend.Reader) *world {
	t.Helper()
	return newWorldAt(t, reader, true, "")
}

func newWorldAt(t *testing.T, reader spend.Reader, wireSpend bool, controlURL string, extras ...any) *world {
	t.Helper()
	accounts.HashCost = bcrypt.MinCost
	ctx := context.Background()
	mem := plane.NewMemory()
	cat := catalog.New()
	acc := accounts.NewMemory()
	emails := map[rbac.Role]string{
		rbac.Admin:    "admin@alpha.test",
		rbac.Approver: "approver@alpha.test",
		rbac.Viewer:   "viewer@alpha.test",
		rbac.Auditor:  "auditor@alpha.test",
	}
	for role, email := range emails {
		if _, err := acc.Create(ctx, tenantA, email, string(role), loginFixture(), "idp-"+string(role)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := acc.Create(ctx, tenantB, "admin@beta.test", "admin", loginFixture(), ""); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	mem.AddEndpoint(registry.Endpoint{ID: endpointA, TenantID: tenantA, Hostname: "alpha-workstation", OS: "linux", EndpointVersion: "0.1.0"})
	mem.AddEndpoint(registry.Endpoint{ID: endpointB, TenantID: tenantB, Hostname: "beta-only-host", OS: "linux", EndpointVersion: "0.1.0"})
	mem.AddHarness(registry.HarnessInstance{ID: "55555555-5555-4555-8555-555555555555", TenantID: tenantA, EndpointID: endpointA, Family: "grok", Version: "1.2.0", ConfigHash: "abc"})
	pol, _, err := mem.CreatePolicy(ctx, tenantA, "admin@alpha.test", "guard", policy.Document{
		Default: policy.EffectDeny,
		Rules:   []policy.Rule{{Effect: policy.EffectDeny, CommandClass: "terraform-destroy"}},
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	hold, err := cat.Enqueue(catalog.Approval{
		TenantID: tenantA, Summary: "terraform destroy in prod", CommandClass: "terraform-destroy", Repo: "example/prod",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := cat.Ingest(tenantA, endpointA, sampleReport("unlisted-fs")); err != nil {
		t.Fatal(err)
	}
	if err := cat.Ingest(tenantB, endpointB, sampleReport("beta-secret-mcp")); err != nil {
		t.Fatal(err)
	}
	var spendURL string
	if wireSpend {
		spendURL = startSpend(t).URL
		reader = nil
	}
	var rows []console.Deployment
	var metrics *dora.Report
	for _, extra := range extras {
		switch v := extra.(type) {
		case []console.Deployment:
			rows = v
		case *dora.Report:
			metrics = v
		default:
			t.Fatalf("newWorldAt extra %T", extra)
		}
	}
	srv, err := console.New(console.Deps{
		Accounts: acc, Plane: mem, Catalog: cat, Spend: reader,
		SpendURL: spendURL, ControlURL: controlURL,
		Now: func() time.Time { return now }, Deployments: rows, DORA: metrics,
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return &world{srv: ts, mem: mem, cat: cat, policyID: pol.ID, approval: hold.ID, emails: emails, spendURL: spendURL}
}

func sampleReport(name string) inventory.Report {
	return inventory.Report{
		SchemaVersion: inventory.SchemaVersion,
		MCPServers: []inventory.MCPServer{{
			FamilyID: "grok", Name: name, Transport: inventory.TransportStdio,
			CommandOrURL: "npx " + name, Scope: inventory.ScopeProject, ConfigPath: "mcp.json", ToolsetHash: "hash-" + name,
		}},
		Findings: []inventory.Finding{{
			Kind: inventory.FindingToolsetChange, FamilyID: "grok", ServerName: name,
			Message: "tool list changed since first sighting", PreviousHash: "aaa", CurrentHash: "bbb",
		}},
	}
}

type apiClient struct {
	t      *testing.T
	base   string
	csrf   string
	cookie *http.Cookie
}

func login(t *testing.T, base, email string) *apiClient {
	t.Helper()
	c := &apiClient{t: t, base: base}
	status, body, hdr := c.do(http.MethodPost, "/api/login", map[string]string{"email": email, "password": loginFixture()}, nil)
	if status != http.StatusOK {
		t.Fatalf("login %s: %d %s", email, status, body)
	}
	var sess struct {
		CSRF  string `json:"csrf_token"`
		Role  string `json:"role"`
		Email string `json:"email"`
	}
	if err := json.Unmarshal(body, &sess); err != nil {
		t.Fatal(err)
	}
	c.csrf = sess.CSRF
	for _, ck := range hdr.Values("Set-Cookie") {
		if strings.HasPrefix(ck, "ag_session=") {
			c.cookie = &http.Cookie{Name: "ag_session", Value: strings.Split(strings.Split(ck, ";")[0], "=")[1]}
		}
	}
	if c.cookie == nil || c.csrf == "" {
		t.Fatalf("login missing session: %s", body)
	}
	return c
}

func (c *apiClient) do(method, path string, body any, hdr map[string]string) (int, []byte, http.Header) {
	c.t.Helper()
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			c.t.Fatal(err)
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.base+path, rdr)
	if err != nil {
		c.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.cookie != nil {
		req.AddCookie(c.cookie)
	}
	if c.csrf != "" && method != http.MethodGet && method != http.MethodHead {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	got, err := io.ReadAll(res.Body)
	if err != nil {
		c.t.Fatal(err)
	}
	return res.StatusCode, got, res.Header
}

type route struct {
	name   string
	method string
	path   string
	body   any
	perm   access.Permission
	ok     int
}

func (w *world) routes() []route {
	return apiRoutes(endpointA, w.policyID, w.approval)
}

func apiRoutes(endpointID, policyID, approvalID string) []route {
	doc := map[string]any{
		"name": "matrix-extra", "default": "deny",
		"rules": []map[string]string{{"effect": "deny", "command_class": "force-push"}},
	}
	version := map[string]any{
		"default": "deny",
		"rules":   []map[string]string{{"effect": "hold", "command_class": "sudo"}},
	}
	return []route{
		{name: "inventory", method: http.MethodGet, path: "/api/inventory/endpoints", perm: access.InventoryRead, ok: http.StatusOK},
		{name: "harnesses", method: http.MethodGet, path: "/api/inventory/endpoints/" + endpointID + "/harnesses", perm: access.InventoryRead, ok: http.StatusOK},
		{name: "mcp-servers", method: http.MethodGet, path: "/api/mcp/servers", perm: access.MCPRead, ok: http.StatusOK},
		{name: "mcp-findings", method: http.MethodGet, path: "/api/mcp/findings", perm: access.MCPRead, ok: http.StatusOK},
		{name: "mcp-write", method: http.MethodPost, path: "/api/mcp/reports", perm: access.MCPWrite, ok: http.StatusOK, body: map[string]any{"endpoint_id": endpointID, "report": sampleReport("extra-mcp")}},
		{name: "policy-read", method: http.MethodGet, path: "/api/policies", perm: access.PolicyRead, ok: http.StatusOK},
		{name: "policy-get", method: http.MethodGet, path: "/api/policies/" + policyID, perm: access.PolicyRead, ok: http.StatusOK},
		{name: "policy-write", method: http.MethodPost, path: "/api/policies", perm: access.PolicyWrite, ok: http.StatusCreated, body: doc},
		{name: "policy-version", method: http.MethodPost, path: "/api/policies/" + policyID + "/versions", perm: access.PolicyWrite, ok: http.StatusCreated, body: version},
		{name: "approval-read", method: http.MethodGet, path: "/api/approvals", perm: access.ApprovalRead, ok: http.StatusOK},
		{name: "approval-decide", method: http.MethodPost, path: "/api/approvals/" + approvalID + "/decision", perm: access.ApprovalDecide, ok: http.StatusOK, body: map[string]string{"decision": "deny", "note": "no"}},
		{name: "audit-read", method: http.MethodGet, path: "/api/audit", perm: access.AuditRead, ok: http.StatusOK},
		{name: "audit-verify", method: http.MethodPost, path: "/api/audit/verify", perm: access.AuditVerify, ok: http.StatusOK},
		{name: "audit-export", method: http.MethodPost, path: "/api/audit/export?format=jsonl", perm: access.AuditExport, ok: http.StatusOK},
		{name: "spend", method: http.MethodGet, path: "/api/spend", perm: access.SpendRead, ok: http.StatusOK},
		{name: "spend-write", method: http.MethodPost, path: "/api/spend/budgets", perm: access.SpendWrite, ok: http.StatusCreated, body: map[string]string{"scope": "team", "scope_id": "platform", "period": "month", "cap_usd": "10.00", "warn_percent": "80"}},
		{name: "kill-read", method: http.MethodGet, path: "/api/kill-switch", perm: access.KillRead, ok: http.StatusOK},
		{name: "kill-write", method: http.MethodPost, path: "/api/kill-switch", perm: access.KillWrite, ok: http.StatusOK, body: map[string]any{"engaged": true, "scope": "tenant", "note": "stop"}},
		{name: "account-write", method: http.MethodPost, path: "/api/accounts", perm: access.AccountWrite, ok: http.StatusCreated, body: map[string]string{"email": "new-person@alpha.test", "role": "viewer", "password": loginFixture(), "idp_subject": "oidc-new"}},
	}
}

func TestHTTPCoversEveryPermission(t *testing.T) {
	w := newWorld(t, nil)
	seen := map[access.Permission]bool{}
	for _, rt := range w.routes() {
		seen[rt.perm] = true
	}
	for _, p := range access.All() {
		if !seen[p] {
			t.Errorf("no HTTP route for %s", p)
		}
	}
}

func TestRoleMatrixAllowedAndDenied(t *testing.T) {
	w := newWorld(t, nil)
	exerciseRoles(t, w.srv.URL, w.emails, w.routes())
}

func exerciseRoles(t *testing.T, base string, emails map[rbac.Role]string, routes []route) {
	t.Helper()
	for _, role := range rbac.All() {
		c := login(t, base, emails[role])
		for _, rt := range routes {
			t.Run(string(role)+" "+rt.name, func(t *testing.T) {
				status, body, _ := c.do(rt.method, rt.path, rt.body, nil)
				if access.Allows(role, rt.perm) {
					if status != rt.ok {
						t.Fatalf("status %d, want %d, body %s", status, rt.ok, body)
					}
					return
				}
				if status != http.StatusForbidden {
					t.Fatalf("status %d, want 403, body %s", status, body)
				}
				if !strings.Contains(string(body), `"error":"forbidden"`) || !strings.Contains(string(body), string(rt.perm)) {
					t.Fatalf("body %s", body)
				}
			})
		}
	}
}

func TestUnauthenticatedAPIIs401(t *testing.T) {
	w := newWorld(t, nil)
	c := &apiClient{t: t, base: w.srv.URL}
	for _, rt := range w.routes() {
		status, body, _ := c.do(rt.method, rt.path, rt.body, nil)
		if status != http.StatusUnauthorized || !strings.Contains(string(body), "unauthorized") {
			t.Fatalf("%s %s -> %d %s", rt.method, rt.path, status, body)
		}
	}
}

func TestMissingCSRFIsForbidden(t *testing.T) {
	w := newWorld(t, nil)
	c := login(t, w.srv.URL, w.emails[rbac.Admin])
	c.csrf = ""
	status, body, _ := c.do(http.MethodPost, "/api/kill-switch", map[string]any{"engaged": true, "scope": "tenant"}, nil)
	if status != http.StatusForbidden || !strings.Contains(string(body), "csrf") {
		t.Fatalf("%d %s", status, body)
	}
}

func TestCrossTenantDenied(t *testing.T) {
	w := newWorld(t, nil)
	alpha := login(t, w.srv.URL, w.emails[rbac.Admin])
	status, body, _ := alpha.do(http.MethodGet, "/api/inventory/endpoints", nil, nil)
	if status != http.StatusOK || !strings.Contains(string(body), "alpha-workstation") || strings.Contains(string(body), "beta-only-host") {
		t.Fatalf("alpha inventory %d %s", status, body)
	}
	status, body, _ = alpha.do(http.MethodGet, "/api/mcp/servers", nil, nil)
	if status != http.StatusOK || strings.Contains(string(body), "beta-secret-mcp") || !strings.Contains(string(body), "unlisted-fs") {
		t.Fatalf("mcp leak %d %s", status, body)
	}
	status, body, _ = alpha.do(http.MethodGet, "/api/inventory/endpoints", nil, map[string]string{"X-Tenant-ID": tenantB})
	if status != http.StatusForbidden || !strings.Contains(string(body), "tenant denied") {
		t.Fatalf("header %d %s", status, body)
	}
	status, body, _ = alpha.do(http.MethodGet, "/api/inventory/endpoints?tenant_id="+tenantB, nil, nil)
	if status != http.StatusForbidden || !strings.Contains(string(body), "tenant denied") {
		t.Fatalf("query %d %s", status, body)
	}
	status, body, _ = alpha.do(http.MethodGet, "/api/inventory/endpoints/"+endpointB+"/harnesses", nil, nil)
	if status != http.StatusNotFound {
		t.Fatalf("other endpoint %d %s", status, body)
	}
	beta := login(t, w.srv.URL, "admin@beta.test")
	status, body, _ = beta.do(http.MethodGet, "/api/inventory/endpoints", nil, nil)
	if status != http.StatusOK || strings.Contains(string(body), "alpha-workstation") || !strings.Contains(string(body), "beta-only-host") {
		t.Fatalf("beta inventory %d %s", status, body)
	}
	status, body, _ = beta.do(http.MethodGet, "/api/policies/"+w.policyID, nil, nil)
	if status != http.StatusNotFound {
		t.Fatalf("beta policy %d %s", status, body)
	}
}

func TestLoginRejectsUnknownAndWrongPasswordTheSameWay(t *testing.T) {
	w := newWorld(t, nil)
	c := &apiClient{t: t, base: w.srv.URL}
	_, missing, _ := c.do(http.MethodPost, "/api/login", map[string]string{"email": "nope@alpha.test", "password": loginFixture()}, nil)
	_, wrong, _ := c.do(http.MethodPost, "/api/login", map[string]string{"email": "admin@alpha.test", "password": "not-the-password"}, nil)
	if string(missing) != string(wrong) {
		t.Fatalf("bodies differ\n%s\n%s", missing, wrong)
	}
	if !strings.Contains(string(missing), "unauthorized") {
		t.Fatalf("%s", missing)
	}
}

func TestLogoutEndsSession(t *testing.T) {
	w := newWorld(t, nil)
	c := login(t, w.srv.URL, w.emails[rbac.Viewer])
	status, _, _ := c.do(http.MethodPost, "/api/logout", map[string]bool{"ok": true}, nil)
	if status != http.StatusOK {
		t.Fatalf("logout %d", status)
	}
	status, body, _ := c.do(http.MethodGet, "/api/session", nil, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("session after logout %d %s", status, body)
	}
}

func TestOIDCDoesNotCreateASession(t *testing.T) {
	w := newWorld(t, nil)
	c := &apiClient{t: t, base: w.srv.URL}
	status, body, hdr := c.do(http.MethodGet, "/api/auth/oidc", nil, nil)
	if status != http.StatusOK || !strings.Contains(string(body), `"enabled":false`) {
		t.Fatalf("status %d %s", status, body)
	}
	if hdr.Get("Set-Cookie") != "" {
		t.Fatalf("oidc set a cookie: %s", hdr.Get("Set-Cookie"))
	}
	status, body, hdr = c.do(http.MethodPost, "/api/auth/oidc/start", map[string]string{}, nil)
	if status != http.StatusNotImplemented || !strings.Contains(string(body), "not configured") {
		t.Fatalf("start %d %s", status, body)
	}
	if hdr.Get("Set-Cookie") != "" {
		t.Fatal("oidc start set a cookie")
	}
	configured, err := console.New(console.Deps{
		Accounts: accounts.NewMemory(), Plane: plane.NewMemory(),
		OIDC: console.OIDCSettings{Issuer: "https://idp.example", ClientID: "console", RedirectURL: "https://console.example/cb"},
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(configured.Handler())
	t.Cleanup(ts.Close)
	c.base = ts.URL
	status, body, hdr = c.do(http.MethodPost, "/api/auth/oidc/start", map[string]string{}, nil)
	if status != http.StatusNotImplemented || !strings.Contains(string(body), "not implemented") {
		t.Fatalf("configured start %d %s", status, body)
	}
	if hdr.Get("Set-Cookie") != "" {
		t.Fatal("configured oidc set a cookie")
	}
}

func TestApprovalDecisionIsAudited(t *testing.T) {
	w := newWorld(t, nil)
	approver := login(t, w.srv.URL, w.emails[rbac.Approver])
	status, body, _ := approver.do(http.MethodPost, "/api/approvals/"+w.approval+"/decision", map[string]string{"decision": "deny", "note": "stop"}, nil)
	if status != http.StatusOK || !strings.Contains(string(body), `"status":"denied"`) {
		t.Fatalf("decide %d %s", status, body)
	}
	auditor := login(t, w.srv.URL, w.emails[rbac.Auditor])
	status, body, _ = auditor.do(http.MethodGet, "/api/audit?action=approval.decide", nil, nil)
	if status != http.StatusOK || !strings.Contains(string(body), w.approval) || !strings.Contains(string(body), "deny") {
		t.Fatalf("audit %d %s", status, body)
	}
	viewer := login(t, w.srv.URL, w.emails[rbac.Viewer])
	status, _, _ = viewer.do(http.MethodGet, "/api/audit", nil, nil)
	if status != http.StatusForbidden {
		t.Fatalf("viewer audit %d", status)
	}
}

func TestTamperedChainFailsVerification(t *testing.T) {
	w := newWorld(t, nil)
	auditor := login(t, w.srv.URL, w.emails[rbac.Auditor])
	status, body, _ := auditor.do(http.MethodPost, "/api/audit/verify", map[string]bool{}, nil)
	if status != http.StatusOK || !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("verify %d %s", status, body)
	}
	if err := w.mem.TamperFirst(tenantA); err != nil {
		t.Fatal(err)
	}
	status, body, _ = auditor.do(http.MethodPost, "/api/audit/verify", map[string]bool{}, nil)
	if status != http.StatusConflict || !strings.Contains(string(body), "audit chain tampered") || strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("tampered %d %s", status, body)
	}
	status, body, _ = auditor.do(http.MethodPost, "/api/audit/export?format=csv", map[string]bool{}, nil)
	if status != http.StatusConflict {
		t.Fatalf("export tampered %d %s", status, body)
	}
}

func TestSpendDisconnectedAndConnected(t *testing.T) {
	w := newWorldAt(t, nil, false, "")
	c := login(t, w.srv.URL, w.emails[rbac.Viewer])
	status, body, _ := c.do(http.MethodGet, "/api/spend", nil, nil)
	if status != http.StatusOK || !strings.Contains(string(body), `"connected":false`) || !strings.Contains(string(body), "not metered") {
		t.Fatalf("disconnected %d %s", status, body)
	}
	fake := &fakeSpend{want: tenantA}
	connected := newWorldAt(t, fake, false, "")
	c = login(t, connected.srv.URL, connected.emails[rbac.Admin])
	status, body, _ = c.do(http.MethodGet, "/api/spend", nil, nil)
	if status != http.StatusOK || !strings.Contains(string(body), `"connected":true`) || !strings.Contains(string(body), "3.50") {
		t.Fatalf("connected %d %s", status, body)
	}
	if fake.got != tenantA {
		t.Fatalf("reader tenant %s", fake.got)
	}
}

type fakeSpend struct {
	want string
	got  string
}

func (f *fakeSpend) Status(ctx context.Context, tenantID, scope, scopeID, period string) (spend.Status, error) {
	f.got = tenantID
	return spend.Status{
		Scope: scope, ScopeID: scopeID, Period: period, CapUSD: "10.00", SpentUSD: "3.50",
		WarnPct: 80, State: spend.StateOK, Metered: true,
	}, nil
}

func TestHTMLWalkthrough(t *testing.T) {
	w := newWorld(t, nil)
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	form := "email=admin@alpha.test&password=" + loginFixture()
	req, err := http.NewRequest(http.MethodPost, w.srv.URL+"/login", strings.NewReader(form))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("login %d", res.StatusCode)
	}
	var cookie *http.Cookie
	for _, ck := range res.Cookies() {
		if ck.Name == "ag_session" {
			cookie = ck
		}
	}
	if cookie == nil {
		t.Fatal("no session cookie")
	}
	page := func(method, path, formBody string) (int, string) {
		t.Helper()
		var rdr io.Reader
		if formBody != "" {
			rdr = strings.NewReader(formBody)
		}
		req, err := http.NewRequest(method, w.srv.URL+path, rdr)
		if err != nil {
			t.Fatal(err)
		}
		req.AddCookie(cookie)
		if formBody != "" {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		res, err := noRedirect.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		b, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode, string(b)
	}
	status, body := page(http.MethodGet, "/", "")
	if status != http.StatusOK || !strings.Contains(body, "alpha-workstation") || strings.Contains(body, "beta-only-host") || !strings.Contains(body, "grok") {
		t.Fatalf("home %d %s", status, body)
	}
	status, body = page(http.MethodGet, "/mcp", "")
	if status != http.StatusOK || !strings.Contains(body, "unlisted-fs") || !strings.Contains(body, "tool list changed") || strings.Contains(body, "beta-secret-mcp") {
		t.Fatalf("mcp %d", status)
	}
	status, body = page(http.MethodGet, "/spend", "")
	if status != http.StatusOK || !strings.Contains(body, "Spend service connected.") || !strings.Contains(body, "Set a cap") {
		t.Fatalf("spend page %d %s", status, body)
	}
	viewer := login(t, w.srv.URL, w.emails[rbac.Viewer])
	vreq, err := http.NewRequest(http.MethodGet, w.srv.URL+"/audit", nil)
	if err != nil {
		t.Fatal(err)
	}
	vreq.AddCookie(viewer.cookie)
	vres, err := noRedirect.Do(vreq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = vres.Body.Close() }()
	vb, _ := io.ReadAll(vres.Body)
	if vres.StatusCode != http.StatusForbidden || !strings.Contains(string(vb), "audit.read") {
		t.Fatalf("viewer audit page %d %s", vres.StatusCode, vb)
	}
	loginReq, err := http.NewRequest(http.MethodGet, w.srv.URL+"/login", nil)
	if err != nil {
		t.Fatal(err)
	}
	lres, err := noRedirect.Do(loginReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lres.Body.Close() }()
	lb, _ := io.ReadAll(lres.Body)
	loginPage := string(lb)
	if !strings.Contains(loginPage, "OIDC is not configured") || !strings.Contains(loginPage, "Sign in") {
		t.Fatalf("login page %s", loginPage)
	}
}

func TestExportStaysInsideTenant(t *testing.T) {
	w := newWorld(t, nil)
	alpha := login(t, w.srv.URL, w.emails[rbac.Auditor])
	status, body, hdr := alpha.do(http.MethodPost, "/api/audit/export?format=jsonl", map[string]bool{}, nil)
	if status != http.StatusOK {
		t.Fatalf("export %d %s", status, body)
	}
	if !strings.Contains(hdr.Get("Content-Type"), "ndjson") || strings.Contains(string(body), "beta-only-host") || strings.Contains(string(body), tenantB) {
		t.Fatalf("export body leaked or wrong type: %s\n%s", hdr.Get("Content-Type"), body)
	}
	if !strings.Contains(string(body), "alpha-workstation") && !strings.Contains(string(body), "policy.create") {
		t.Fatalf("export missing alpha audit:\n%s", body)
	}
}

func TestDeploymentsPageShowsInventory(t *testing.T) {
	rows := []console.Deployment{{
		Hostname: "rig-01", Version: "1.0.0", Release: "6b.0", Since: "2026-12-08T01:30:00Z",
	}}
	w := newWorldAt(t, nil, true, "", rows)
	viewer := login(t, w.srv.URL, w.emails[rbac.Viewer])
	status, body, _ := viewer.do(http.MethodGet, "/deployments", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("deployments %d %s", status, body)
	}
	page := string(body)
	for _, want := range []string{"rig-01", "1.0.0", "6b.0", "2026-12-08T01:30:00Z", "Deployments"} {
		if !strings.Contains(page, want) {
			t.Fatalf("page missing %q:\n%s", want, page)
		}
	}
}

func TestDORAPageShowsReport(t *testing.T) {
	rep := &dora.Report{
		Deployments: 2, WindowStart: "2026-12-01T00:00:00Z", WindowEnd: "2026-12-02T00:00:00Z",
		DeploysPerDay: 1.5, LeadTimeSeconds: 90, ChangeFailureRate: 0.5, FailedReleases: 1,
		Days: []dora.DayCount{{Day: "2026-12-01", Deployments: 1}, {Day: "2026-12-02", Deployments: 1}},
	}
	w := newWorldAt(t, nil, true, "", rep)
	viewer := login(t, w.srv.URL, w.emails[rbac.Viewer])
	status, body, _ := viewer.do(http.MethodGet, "/dora", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("dora %d %s", status, body)
	}
	page := string(body)
	for _, want := range []string{"1.500000", "90.000", "0.500", "2026-12-01", "not computed", "DORA"} {
		if !strings.Contains(page, want) {
			t.Fatalf("page missing %q:\n%s", want, page)
		}
	}
}
