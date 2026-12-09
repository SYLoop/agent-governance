package console_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SYProds/agent-governance/auth"
	"github.com/SYProds/agent-governance/auth/authtest"
	"github.com/yansigit/agent-governance/console"
	"github.com/yansigit/agent-governance/console/accounts"
	"github.com/yansigit/agent-governance/console/plane"
)

const oidcAudience = "https://api.agent-governance.test"

// fakeIdP is Auth0's /authorize redirect target and /oauth/token endpoint.
// The token endpoint checks the PKCE verifier against the challenge it saw.
type fakeIdP struct {
	srv       *httptest.Server
	iss       *authtest.Issuer
	mu        sync.Mutex
	challenge string
	token     authtest.Token
}

func newFakeIdP(t *testing.T) *fakeIdP {
	t.Helper()
	iss, err := authtest.New("idp-1")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeIdP{iss: iss}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/jwks.json", func(w http.ResponseWriter, r *http.Request) {
		b, _ := iss.JWKS()
		_, _ = w.Write(b)
	})
	mux.HandleFunc("POST /oauth/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		f.mu.Lock()
		want, tok := f.challenge, f.token
		f.mu.Unlock()
		if r.PostForm.Get("code") != "good-code" || base64.RawURLEncoding.EncodeToString(sum[:]) != want {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusForbidden)
			return
		}
		raw, err := iss.Mint(tok)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"` + raw + `","token_type":"Bearer"}`))
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

type oidcWorld struct {
	idp     *fakeIdP
	console *httptest.Server
	plane   *plane.Memory
}

func newOIDCWorld(t *testing.T) *oidcWorld {
	t.Helper()
	idp := newFakeIdP(t)
	v, err := auth.NewVerifier(auth.Config{Issuer: idp.srv.URL + "/", Audience: oidcAudience, JWKSURL: idp.srv.URL + "/.well-known/jwks.json"})
	if err != nil {
		t.Fatal(err)
	}
	mem := plane.NewMemory()
	srv, err := console.New(console.Deps{
		Accounts: accounts.NewMemory(), Plane: mem,
		OIDC: console.OIDCSettings{
			Issuer: idp.srv.URL + "/", ClientID: "console-client", RedirectURL: "https://console.test/auth/callback",
			Audience: oidcAudience, Verifier: v,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return &oidcWorld{idp: idp, console: ts, plane: mem}
}

var noRedirect = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// start hits /auth/login and returns the state; the IdP records the challenge.
func (w *oidcWorld) start(t *testing.T) string {
	t.Helper()
	resp, err := noRedirect.Get(w.console.URL + "/auth/login")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	loc, err := url.Parse(resp.Header.Get("Location"))
	if resp.StatusCode != http.StatusFound || err != nil || !strings.HasPrefix(loc.String(), w.idp.srv.URL+"/authorize?") {
		t.Fatalf("login redirect %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	q := loc.Query()
	for k, want := range map[string]string{"response_type": "code", "client_id": "console-client", "audience": oidcAudience, "code_challenge_method": "S256", "redirect_uri": "https://console.test/auth/callback"} {
		if q.Get(k) != want {
			t.Fatalf("authorize %s=%q, want %q", k, q.Get(k), want)
		}
	}
	w.idp.mu.Lock()
	w.idp.challenge = q.Get("code_challenge")
	w.idp.mu.Unlock()
	return q.Get("state")
}

func (w *oidcWorld) callback(t *testing.T, query string) (*http.Response, *http.Cookie) {
	t.Helper()
	resp, err := noRedirect.Get(w.console.URL + "/auth/callback?" + query)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	for _, c := range resp.Cookies() {
		if c.Name == "ag_session" && c.Value != "" {
			return resp, c
		}
	}
	return resp, nil
}

func (w *oidcWorld) token(tenant string, roles ...string) authtest.Token {
	return authtest.Token{Issuer: w.idp.srv.URL + "/", Audience: oidcAudience, Subject: "auth0|alice", TenantID: tenant, Roles: roles, TTL: 15 * time.Minute}
}

func TestOIDCLoginCreatesSessionFromClaims(t *testing.T) {
	w := newOIDCWorld(t)
	w.idp.token = w.token(tenantA, "viewer", "approver")
	state := w.start(t)
	resp, cookie := w.callback(t, "code=good-code&state="+url.QueryEscape(state))
	if resp.StatusCode != http.StatusSeeOther || cookie == nil {
		t.Fatalf("callback %d cookie=%v", resp.StatusCode, cookie)
	}
	req, _ := http.NewRequest(http.MethodGet, w.console.URL+"/api/session", nil)
	req.AddCookie(cookie)
	sr, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	_, _ = io.Copy(&b, sr.Body)
	_ = sr.Body.Close()
	if sr.StatusCode != http.StatusOK || !strings.Contains(b.String(), `"tenant_id":"`+tenantA+`"`) || !strings.Contains(b.String(), `"role":"approver"`) {
		t.Fatalf("session %d %s", sr.StatusCode, b.String())
	}
	entries, err := w.plane.ListAudit(context.Background(), tenantA, plane.AuditFilter{Action: "auth.login"})
	if err != nil || len(entries) != 1 || entries[0].Actor != "auth0|alice" {
		t.Fatalf("login audit %v %+v", err, entries)
	}
	// State is single use: replaying the callback fails.
	if resp, cookie := w.callback(t, "code=good-code&state="+url.QueryEscape(state)); resp.StatusCode != http.StatusBadRequest || cookie != nil {
		t.Fatalf("replay %d cookie=%v", resp.StatusCode, cookie)
	}
}

func TestOIDCLoginRejections(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(w *oidcWorld, tok *authtest.Token, state *string, code *string)
		status int
	}{
		{"unknown state", func(_ *oidcWorld, _ *authtest.Token, s *string, _ *string) { *s = "forged" }, http.StatusBadRequest},
		{"bad code", func(_ *oidcWorld, _ *authtest.Token, _ *string, c *string) { *c = "stolen" }, http.StatusBadGateway},
		{"wrong audience", func(_ *oidcWorld, t *authtest.Token, _ *string, _ *string) { t.Audience = "https://other.test" }, http.StatusUnauthorized},
		{"expired", func(_ *oidcWorld, t *authtest.Token, _ *string, _ *string) { t.Now = time.Now().Add(-time.Hour) }, http.StatusUnauthorized},
		{"no tenant", func(_ *oidcWorld, t *authtest.Token, _ *string, _ *string) { t.TenantID = "" }, http.StatusForbidden},
		{"no console role", func(_ *oidcWorld, t *authtest.Token, _ *string, _ *string) { t.Roles = []string{"service"} }, http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := newOIDCWorld(t)
			tok := w.token(tenantA, "admin")
			state := w.start(t)
			code := "good-code"
			tc.mutate(w, &tok, &state, &code)
			w.idp.token = tok
			resp, cookie := w.callback(t, "code="+code+"&state="+url.QueryEscape(state))
			if resp.StatusCode != tc.status || cookie != nil {
				t.Fatalf("status %d want %d, cookie=%v", resp.StatusCode, tc.status, cookie)
			}
		})
	}
	w := newOIDCWorld(t)
	w.idp.token = w.token(tenantA, "service")
	state := w.start(t)
	w.callback(t, "code=good-code&state="+url.QueryEscape(state))
	entries, err := w.plane.ListAudit(context.Background(), tenantA, plane.AuditFilter{Action: "auth.login_denied"})
	if err != nil || len(entries) != 1 {
		t.Fatalf("denied audit %v %+v", err, entries)
	}
}
