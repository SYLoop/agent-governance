package api_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/SYProds/agent-governance/auth"
	"github.com/SYProds/agent-governance/auth/authtest"
	"github.com/yansigit/agent-governance/services/api"
	"github.com/yansigit/agent-governance/services/policy/metrics"
)

const (
	testIss = "https://tenant.auth0.test/"
	testAud = "https://api.agent-governance.test"
)

type authRig struct {
	srv *httptest.Server
	iss *authtest.Issuer
	m   *metrics.Metrics
}

// newAuthRig serves the real Handler with no database. Requests that pass
// auth reach either the spend echo handler or a handler that rejects before
// touching the store.
func newAuthRig(t *testing.T, legacy bool) *authRig {
	t.Helper()
	iss, err := authtest.New("k1")
	if err != nil {
		t.Fatal(err)
	}
	jwks, _ := iss.JWKS()
	keys := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(jwks) }))
	t.Cleanup(keys.Close)
	v, err := auth.NewVerifier(auth.Config{Issuer: testIss, Audience: testAud, JWKSURL: keys.URL})
	if err != nil {
		t.Fatal(err)
	}
	m := metrics.New()
	s := api.NewServer(nil, m)
	s.Verifier = v
	s.AllowLegacyHeaders = legacy
	s.Spend = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, _ := auth.FromContext(r.Context())
		_, _ = io.WriteString(w, "spend ok tenant="+c.TenantID)
	})
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return &authRig{srv: srv, iss: iss, m: m}
}

func (a *authRig) token(t *testing.T, tenant string, roles []string, mod func(*authtest.Token)) string {
	t.Helper()
	tk := authtest.Token{Issuer: testIss, Audience: testAud, Subject: "auth0|u1", TenantID: tenant, Roles: roles, TTL: time.Minute}
	if mod != nil {
		mod(&tk)
	}
	s, err := a.iss.Mint(tk)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (a *authRig) call(t *testing.T, method, path, tok string, hdr map[string]string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, a.srv.URL+path, strings.NewReader("{}"))
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestEveryRouteHasARolePolicy(t *testing.T) {
	s := api.NewServer(nil, metrics.New())
	s.Spend = http.NotFoundHandler()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Handler panicked: %v", r)
		}
	}()
	_ = s.Handler()
}

func TestBearerRejections(t *testing.T) {
	a := newAuthRig(t, false)
	other, _ := authtest.New("k1")
	forged, _ := other.Mint(authtest.Token{Issuer: testIss, Audience: testAud, Subject: "x", TenantID: "t1", Roles: []string{"admin"}, TTL: time.Minute})
	cases := []struct {
		name   string
		method string
		path   string
		tok    string
		want   int
	}{
		{"no token", "GET", "/v1/budgets", "", 401},
		{"no token, header only", "GET", "/v1/tenants/t1/endpoints", "", 401},
		{"wrong audience", "GET", "/v1/budgets", a.token(t, "t1", []string{"admin"}, func(tk *authtest.Token) { tk.Audience = "https://other" }), 401},
		{"expired", "GET", "/v1/budgets", a.token(t, "t1", []string{"admin"}, func(tk *authtest.Token) { tk.TTL = -time.Hour }), 401},
		{"forged signature", "GET", "/v1/budgets", forged, 401},
		{"no tenant claim", "GET", "/v1/budgets", a.token(t, "", []string{"admin"}, nil), 403},
		{"viewer writes policy", "POST", "/v1/tenants/t1/policies", a.token(t, "t1", []string{"viewer"}, nil), 403},
		{"viewer reads audit", "GET", "/v1/tenants/t1/audit", a.token(t, "t1", []string{"viewer"}, nil), 403},
		{"admin decides override", "POST", "/v1/overrides", a.token(t, "t1", []string{"admin"}, nil), 200},
		{"viewer decides override", "POST", "/v1/overrides", a.token(t, "t1", []string{"viewer"}, nil), 403},
		{"unknown role", "GET", "/v1/budgets", a.token(t, "t1", []string{"contractor"}, nil), 403},
		{"service engages kill switch", "POST", "/v1/tenants/t1/kills", a.token(t, "t1", []string{"service"}, nil), 403},
		{"other tenant in path", "GET", "/v1/tenants/t2/endpoints", a.token(t, "t1", []string{"admin"}, nil), 403},
		{"other tenant in query", "GET", "/v1/rollups?tenant_id=t2", a.token(t, "t1", []string{"admin"}, nil), 403},
		{"valid viewer read", "GET", "/v1/budgets", a.token(t, "t1", []string{"viewer"}, nil), 200},
	}
	for _, tc := range cases {
		got, body := a.call(t, tc.method, tc.path, tc.tok, map[string]string{"X-Tenant-ID": "t1"})
		if got != tc.want {
			t.Errorf("%s: %s %s = %d (%s), want %d", tc.name, tc.method, tc.path, got, body, tc.want)
		}
	}
	// The claims, not a header, carry the tenant to the handler.
	if _, body := a.call(t, "GET", "/v1/budgets", a.token(t, "t1", []string{"viewer"}, nil), map[string]string{"X-Tenant-ID": "t9"}); body != "spend ok tenant=t1" {
		t.Fatalf("handler saw %q", body)
	}
}

func TestLegacyHeadersDuringMigration(t *testing.T) {
	a := newAuthRig(t, true)
	// No bearer: the legacy header path runs (its tenant check rejects a
	// mismatch before the store is touched).
	if got, _ := a.call(t, "GET", "/v1/tenants/t1/endpoints", "", map[string]string{"X-Tenant-ID": "t2"}); got != 403 {
		t.Fatalf("legacy mismatch = %d, want 403", got)
	}
	if got, _ := a.call(t, "GET", "/v1/budgets", "", nil); got != 200 {
		t.Fatalf("legacy spend read = %d, want 200", got)
	}
	// A bearer token is still verified and fails closed, even in dual mode.
	bad := a.token(t, "t1", []string{"admin"}, func(tk *authtest.Token) { tk.TTL = -time.Hour })
	if got, _ := a.call(t, "GET", "/v1/budgets", bad, nil); got != 401 {
		t.Fatalf("expired token in dual mode = %d, want 401", got)
	}
	if got, _ := a.call(t, "GET", "/v1/budgets", a.token(t, "t1", []string{"viewer"}, nil), nil); got != 200 {
		t.Fatalf("jwt in dual mode = %d, want 200", got)
	}

	rec := httptest.NewRecorder()
	a.m.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	for _, want := range []string{
		`governance_api_auth_requests_total{method="legacy_header"} 2`,
		`governance_api_auth_requests_total{method="jwt"} 1`,
	} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("metrics missing %s", want)
		}
	}
}
