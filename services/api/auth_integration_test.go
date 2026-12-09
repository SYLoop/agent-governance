//go:build integration

package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SYProds/agent-governance/auth"
	"github.com/SYProds/agent-governance/auth/authtest"
	"github.com/yansigit/agent-governance/services/api"
	"github.com/yansigit/agent-governance/services/policy/metrics"
)

// TestBearerAuthEndToEnd runs bearer-only mode against Postgres: an admin
// creates a tenant, a machine client (role service) enrols an endpoint, a
// viewer reads it, the audit actor is the token subject, and the JWKS outage
// drill passes (cached key works, a new key fails closed).
func TestBearerAuthEndToEnd(t *testing.T) {
	reset(t)
	iss, err := authtest.New("k1")
	if err != nil {
		t.Fatal(err)
	}
	var down atomic.Bool
	jwks, _ := iss.JWKS()
	keys := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if down.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write(jwks)
	}))
	defer keys.Close()
	v, err := auth.NewVerifier(auth.Config{Issuer: testIss, Audience: testAud, JWKSURL: keys.URL, RefreshEvery: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}
	s := api.NewServer(db, metrics.New())
	s.Verifier = v
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	mint := func(i *authtest.Issuer, sub, tenant string, roles ...string) string {
		tok, err := i.Mint(authtest.Token{Issuer: testIss, Audience: testAud, Subject: sub, TenantID: tenant, Roles: roles, TTL: time.Minute})
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	call := func(method, path, tok, body string, want int) map[string]any {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var out any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		if resp.StatusCode != want {
			t.Fatalf("%s %s = %d (%v), want %d", method, path, resp.StatusCode, out, want)
		}
		m, _ := out.(map[string]any)
		if m == nil {
			m = map[string]any{"list": out}
		}
		return m
	}

	tenant := call("POST", "/v1/tenants", mint(iss, "auth0|admin", "bootstrap", "admin"), `{"name":"auth-e2e"}`, 201)["id"].(string)
	agentTok := mint(iss, "endpoint-agent@clients", tenant, "service")
	ep := call("POST", "/v1/tenants/"+tenant+"/endpoints", agentTok, `{"hostname":"m2m-01","os":"linux","endpoint_version":"1.0.0"}`, 201)["id"].(string)

	viewer := mint(iss, "auth0|viewer", tenant, "viewer")
	list := call("GET", "/v1/tenants/"+tenant+"/endpoints", viewer, "", 200)["list"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["id"] != ep {
		t.Fatalf("endpoints = %v", list)
	}
	call("GET", "/v1/tenants/"+tenant+"/audit", viewer, "", 403)
	call("POST", "/v1/tenants/"+tenant+"/endpoints", viewer, `{"hostname":"x","os":"linux","endpoint_version":"1"}`, 403)
	call("GET", "/v1/tenants/"+tenant+"/endpoints", mint(iss, "auth0|other", "another-tenant", "admin"), "", 403)

	audit := call("GET", "/v1/tenants/"+tenant+"/audit?target="+ep, mint(iss, "auth0|auditor", tenant, "auditor"), "", 200)["list"].([]any)
	var actor string
	for _, e := range audit {
		if e.(map[string]any)["action"] == "endpoint.enroll" {
			actor = e.(map[string]any)["actor"].(string)
		}
	}
	if actor != "endpoint-agent@clients" {
		t.Fatalf("enroll audit actor = %q, want the token subject; audit = %v", actor, audit)
	}

	// Outage drill.
	down.Store(true)
	call("GET", "/v1/tenants/"+tenant+"/endpoints", viewer, "", 200)
	rotated, _ := authtest.New("k2")
	call("GET", "/v1/tenants/"+tenant+"/endpoints", mint(rotated, "auth0|viewer", tenant, "viewer"), "", 401)
}
