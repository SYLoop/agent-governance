package console

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/SYProds/agent-governance/auth"
	"github.com/yansigit/agent-governance/console/accounts"
	"github.com/yansigit/agent-governance/contracts/rbac"
)

// pendingLogins holds the state and PKCE verifier of logins in flight.
// Single use, ten-minute life, process memory like the session store.
type pendingLogins struct {
	mu    sync.Mutex
	items map[string]pendingLogin
}

type pendingLogin struct {
	verifier string
	expires  time.Time
}

func (p *pendingLogins) put(state, verifier string, exp time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.items == nil {
		p.items = map[string]pendingLogin{}
	}
	p.items[state] = pendingLogin{verifier: verifier, expires: exp}
}

func (p *pendingLogins) take(state string, now time.Time) (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	l, ok := p.items[state]
	delete(p.items, state)
	if !ok || !now.Before(l.expires) {
		return "", false
	}
	return l.verifier, true
}

func randomB64(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// oidcBase is the issuer with one trailing slash.
// shortcut: Auth0's fixed /authorize and /oauth/token paths; use OIDC discovery to support other providers.
func (o OIDCSettings) oidcBase() string {
	return strings.TrimRight(strings.TrimSpace(o.Issuer), "/") + "/"
}

// authLogin starts the authorization-code + PKCE flow at Universal Login.
func (s *Server) authLogin(w http.ResponseWriter, r *http.Request) {
	if !s.oidc.Enabled() {
		http.Error(w, "oidc is not configured", http.StatusNotFound)
		return
	}
	state, err := randomB64(32)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	verifier, err := randomB64(32)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	s.logins.put(state, verifier, s.clock().Add(10*time.Minute))
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {s.oidc.ClientID},
		"redirect_uri":          {s.oidc.RedirectURL},
		"scope":                 {"openid profile email"},
		"audience":              {s.oidc.Audience},
		"state":                 {state},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
	}
	http.Redirect(w, r, s.oidc.oidcBase()+"authorize?"+q.Encode(), http.StatusFound)
}

// authCallback exchanges the code on the server, verifies the access token,
// and issues the console session from its tenant_id and roles claims.
// Tokens are never sent to the browser.
func (s *Server) authCallback(w http.ResponseWriter, r *http.Request) {
	if !s.oidc.Enabled() || s.oidc.Verifier == nil {
		http.Error(w, "oidc is not configured", http.StatusNotFound)
		return
	}
	q := r.URL.Query()
	if e := q.Get("error"); e != "" {
		log.Printf("oidc login failed at the provider: %s", e)
		s.loginFailed(w, http.StatusUnauthorized, "The identity provider refused the sign-in.")
		return
	}
	verifier, ok := s.logins.take(q.Get("state"), s.clock())
	if !ok || q.Get("code") == "" {
		s.loginFailed(w, http.StatusBadRequest, "The sign-in link expired. Start again.")
		return
	}
	tok, err := s.exchange(r, q.Get("code"), verifier)
	if err != nil {
		log.Printf("oidc token exchange: %v", err)
		s.loginFailed(w, http.StatusBadGateway, "The identity provider did not return a token.")
		return
	}
	c, err := s.oidc.Verifier.Verify(r.Context(), tok)
	if err != nil {
		log.Printf("oidc access token rejected: %v", err)
		s.loginFailed(w, http.StatusUnauthorized, "The identity provider returned a token this console does not accept.")
		return
	}
	role := consoleRole(c.Roles)
	if c.TenantID == "" || role == "" {
		if c.TenantID != "" {
			s.auditAuth(r, c, "auth.login_denied", "no console role")
		}
		s.loginFailed(w, http.StatusForbidden, "Your account has no console role. Ask an admin.")
		return
	}
	s.auditAuth(r, c, "auth.login", role)
	if _, err := s.issue(w, accounts.Account{ID: c.Subject, TenantID: c.TenantID, Email: c.Subject, Role: role, IDPSubject: c.Subject}); err != nil {
		s.writeErr(w, r, err)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// consoleRole picks the most privileged console role in the token, in the
// order of rbac.All. The console session holds one role.
func consoleRole(roles []string) string {
	for _, want := range rbac.All() {
		for _, r := range roles {
			if r == string(want) {
				return r
			}
		}
	}
	return ""
}

func (s *Server) exchange(r *http.Request, code, verifier string) (string, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {s.oidc.ClientID},
		"code":          {code},
		"code_verifier": {verifier},
		"redirect_uri":  {s.oidc.RedirectURL},
	}
	if s.oidc.ClientSecret != "" {
		form.Set("client_secret", s.oidc.ClientSecret)
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, s.oidc.oidcBase()+"oauth/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", &exchangeError{status: resp.StatusCode}
	}
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.AccessToken == "" {
		return "", &exchangeError{status: resp.StatusCode}
	}
	return out.AccessToken, nil
}

type exchangeError struct{ status int }

func (e *exchangeError) Error() string { return "token endpoint status " + http.StatusText(e.status) }

func (s *Server) auditAuth(r *http.Request, c auth.Claims, action, detail string) {
	payload, _ := json.Marshal(map[string]string{"method": "oidc", "detail": detail})
	if err := s.plane.AppendAudit(r.Context(), c.TenantID, c.Subject, action, c.Subject, payload, s.clock()); err != nil {
		log.Printf("audit %s for %s: %v", action, c.Subject, err)
	}
}

func (s *Server) loginFailed(w http.ResponseWriter, status int, msg string) {
	s.render(w, status, view{Page: "login", Title: "Sign in", Error: msg, OIDCEnabled: s.oidc.Enabled(), OIDCNote: s.oidcNote()})
}
