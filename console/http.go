package console

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/SYProds/agent-governance/auth"
	"github.com/yansigit/agent-governance/console/access"
	"github.com/yansigit/agent-governance/console/accounts"
	"github.com/yansigit/agent-governance/console/catalog"
	"github.com/yansigit/agent-governance/console/plane"
	"github.com/yansigit/agent-governance/contracts/spend"
	"github.com/yansigit/agent-governance/observability"
	"github.com/yansigit/agent-governance/ops/dora"
	"github.com/yansigit/agent-governance/services/audit"
)

const (
	permSession access.Permission = ""
	maxBody                       = 1 << 20
)

// OIDCSettings configures the authorization-code + PKCE login (oidc.go).
// Verifier checks the access token the console receives from the issuer.
type OIDCSettings struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	RedirectURL  string
	Audience     string
	Verifier     *auth.Verifier
}

// Enabled reports whether an operator set an issuer, client id, and redirect URL.
func (o OIDCSettings) Enabled() bool {
	return strings.TrimSpace(o.Issuer) != "" &&
		strings.TrimSpace(o.ClientID) != "" &&
		strings.TrimSpace(o.RedirectURL) != ""
}

// Deps are the console's collaborators. Accounts and Plane are required.
type Deps struct {
	Accounts     accounts.Store
	Plane        plane.Backend
	Catalog      *catalog.Catalog
	Spend        spend.Reader
	SpendURL     string
	ControlURL   string
	OIDC         OIDCSettings
	SecureCookie bool
	Now          func() time.Time
	Deployments  []Deployment
	DORA         *dora.Report
}

// Deployment is one row of the rollout inventory shown on /deployments.
type Deployment struct {
	Hostname string
	Version  string
	Release  string
	Since    string
}

// Server is the console HTTP handler.
type Server struct {
	accounts     accounts.Store
	plane        plane.Backend
	catalog      *catalog.Catalog
	spend        spend.Reader
	spendAPI     *SpendAPI
	controlAPI   *ControlAPI
	oidc         OIDCSettings
	secureCookie bool
	now          func() time.Time
	sessions     *sessionStore
	logins       pendingLogins
	pages        *pageSet
	deployments  []Deployment
	dora         *dora.Report
}

// New builds a server. Catalog nil becomes an empty catalog.
func New(d Deps) (*Server, error) {
	if d.Accounts == nil || d.Plane == nil {
		return nil, errors.New("console: accounts and plane are required")
	}
	if d.Catalog == nil {
		d.Catalog = catalog.New()
	}
	pages, err := parsePages()
	if err != nil {
		return nil, err
	}
	return &Server{
		accounts: d.Accounts, plane: d.Plane, catalog: d.Catalog, spend: d.Spend,
		spendAPI: newSpendAPI(d.SpendURL), controlAPI: newControlAPI(d.ControlURL),
		oidc: d.OIDC, secureCookie: d.SecureCookie, now: d.Now,
		sessions: newSessionStore(), pages: pages, deployments: d.Deployments, dora: d.DORA,
	}, nil
}

func (s *Server) clock() time.Time {
	if s.now != nil {
		return s.now().UTC()
	}
	return time.Now().UTC()
}

// Handler routes the console pages and the JSON API.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /login", s.pageLogin)
	mux.HandleFunc("POST /login", s.pageLoginPost)
	mux.HandleFunc("POST /api/login", s.apiLogin)
	mux.HandleFunc("GET /api/auth/oidc", s.apiOIDC)
	mux.HandleFunc("POST /api/auth/oidc/start", s.apiOIDCStart)
	mux.HandleFunc("GET /auth/login", s.authLogin)
	mux.HandleFunc("GET /auth/callback", s.authCallback)
	mux.HandleFunc("GET /static/app.css", s.serveCSS)

	mux.HandleFunc("POST /logout", s.protected(permSession, false, s.pageLogout))
	mux.HandleFunc("GET /{$}", s.protected(access.InventoryRead, false, s.pageInventory))
	mux.HandleFunc("GET /mcp", s.protected(access.MCPRead, false, s.pageMCP))
	mux.HandleFunc("GET /policies", s.protected(access.PolicyRead, false, s.pagePolicies))
	mux.HandleFunc("GET /policies/{id}", s.protected(access.PolicyRead, false, s.pagePolicy))
	mux.HandleFunc("POST /policies", s.protected(access.PolicyWrite, false, s.pageCreatePolicy))
	mux.HandleFunc("POST /policies/{id}/versions", s.protected(access.PolicyWrite, false, s.pageAddVersion))
	mux.HandleFunc("GET /approvals", s.protected(access.ApprovalRead, false, s.pageApprovals))
	mux.HandleFunc("POST /approvals/{id}/decision", s.protected(access.ApprovalDecide, false, s.pageDecide))
	mux.HandleFunc("GET /audit", s.protected(access.AuditRead, false, s.pageAudit))
	mux.HandleFunc("POST /audit/verify", s.protected(access.AuditVerify, false, s.pageVerify))
	mux.HandleFunc("POST /audit/export", s.protected(access.AuditExport, false, s.pageExport))
	mux.HandleFunc("GET /spend", s.protected(access.SpendRead, false, s.pageSpend))
	mux.HandleFunc("POST /spend/budgets", s.protected(access.SpendWrite, false, s.pageSpendWrite))
	mux.HandleFunc("GET /kill-switch", s.protected(access.KillRead, false, s.pageKill))
	mux.HandleFunc("GET /deployments", s.protected(access.InventoryRead, false, s.pageDeployments))
	mux.HandleFunc("GET /dora", s.protected(access.InventoryRead, false, s.pageDORA))
	mux.HandleFunc("POST /kill-switch", s.protected(access.KillWrite, false, s.pageKillPost))

	mux.HandleFunc("GET /api/session", s.protected(permSession, true, s.apiSession))
	mux.HandleFunc("POST /api/logout", s.protected(permSession, true, s.apiLogout))
	mux.HandleFunc("POST /api/accounts", s.protected(access.AccountWrite, true, s.apiCreateAccount))
	mux.HandleFunc("GET /api/inventory/endpoints", s.protected(access.InventoryRead, true, s.apiEndpoints))
	mux.HandleFunc("GET /api/inventory/endpoints/{id}/harnesses", s.protected(access.InventoryRead, true, s.apiHarnesses))
	mux.HandleFunc("GET /api/mcp/servers", s.protected(access.MCPRead, true, s.apiMCPServers))
	mux.HandleFunc("GET /api/mcp/findings", s.protected(access.MCPRead, true, s.apiMCPFindings))
	mux.HandleFunc("POST /api/mcp/reports", s.protected(access.MCPWrite, true, s.apiIngest))
	mux.HandleFunc("GET /api/policies", s.protected(access.PolicyRead, true, s.apiPolicies))
	mux.HandleFunc("GET /api/policies/{id}", s.protected(access.PolicyRead, true, s.apiPolicy))
	mux.HandleFunc("POST /api/policies", s.protected(access.PolicyWrite, true, s.apiCreatePolicy))
	mux.HandleFunc("POST /api/policies/{id}/versions", s.protected(access.PolicyWrite, true, s.apiAddVersion))
	mux.HandleFunc("GET /api/approvals", s.protected(access.ApprovalRead, true, s.apiApprovals))
	mux.HandleFunc("POST /api/approvals/{id}/decision", s.protected(access.ApprovalDecide, true, s.apiDecide))
	mux.HandleFunc("GET /api/audit", s.protected(access.AuditRead, true, s.apiAudit))
	mux.HandleFunc("POST /api/audit/verify", s.protected(access.AuditVerify, true, s.apiVerify))
	mux.HandleFunc("POST /api/audit/export", s.protected(access.AuditExport, true, s.apiExport))
	mux.HandleFunc("GET /api/spend", s.protected(access.SpendRead, true, s.apiSpend))
	mux.HandleFunc("POST /api/spend/budgets", s.protected(access.SpendWrite, true, s.apiSpendWrite))
	mux.HandleFunc("PATCH /api/spend/budgets/{id}", s.protected(access.SpendWrite, true, s.apiSpendUpdate))
	mux.HandleFunc("GET /api/kill-switch", s.protected(access.KillRead, true, s.apiKill))
	mux.HandleFunc("POST /api/kill-switch", s.protected(access.KillWrite, true, s.apiKillPost))

	return observability.Wrap("console", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		mux.ServeHTTP(w, r)
	}))
}

type handler func(http.ResponseWriter, *http.Request, session)

func (s *Server) protected(perm access.Permission, asJSON bool, h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess, ok := s.gate(w, r, perm, asJSON)
		if !ok {
			return
		}
		h(w, r, sess)
	}
}

func (s *Server) gate(w http.ResponseWriter, r *http.Request, perm access.Permission, asJSON bool) (session, bool) {
	sess, ok := s.current(r)
	if !ok {
		s.unauth(w, r, asJSON)
		return session{}, false
	}
	if tenantMismatch(r, sess.TenantID) {
		s.deny(w, r, sess, asJSON, http.StatusForbidden, "tenant denied", "")
		return session{}, false
	}
	if perm != "" && !sess.allows(perm) {
		s.deny(w, r, sess, asJSON, http.StatusForbidden, "forbidden", string(perm))
		return session{}, false
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && !csrfOK(sess, r) {
		s.deny(w, r, sess, asJSON, http.StatusForbidden, "csrf", "")
		return session{}, false
	}
	return sess, true
}

func (s *Server) current(r *http.Request) (session, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return session{}, false
	}
	return s.sessions.get(c.Value, s.clock())
}

func tenantMismatch(r *http.Request, tenant string) bool {
	if h := strings.TrimSpace(r.Header.Get("X-Tenant-ID")); h != "" && h != tenant {
		return true
	}
	if q := strings.TrimSpace(r.URL.Query().Get("tenant_id")); q != "" && q != tenant {
		return true
	}
	return false
}

func csrfOK(sess session, r *http.Request) bool {
	got := r.Header.Get("X-CSRF-Token")
	if got == "" {
		_ = r.ParseForm()
		got = r.FormValue("csrf_token")
	}
	a := []byte(sess.CSRF)
	b := []byte(got)
	if len(a) == 0 || len(a) != len(b) {
		return false
	}
	diff := 0
	for i := range a {
		diff |= int(a[i] ^ b[i])
	}
	return diff == 0
}

func (s *Server) unauth(w http.ResponseWriter, r *http.Request, asJSON bool) {
	if asJSON || strings.HasPrefix(r.URL.Path, "/api/") {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (s *Server) deny(w http.ResponseWriter, r *http.Request, sess session, asJSON bool, status int, msg, perm string) {
	if asJSON {
		body := map[string]string{"error": msg}
		if perm != "" {
			body["permission"] = perm
		}
		writeJSON(w, status, body)
		return
	}
	v := s.shell(sess, "forbidden", "Forbidden")
	v.Error = msg
	if perm != "" {
		v.Error = "You do not have " + perm + "."
	}
	s.render(w, status, v)
}

func (s *Server) issue(w http.ResponseWriter, acc accounts.Account) (session, error) {
	sess, err := s.sessions.create(acc, s.clock())
	if err != nil {
		return session{}, err
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: sess.ID, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: s.secureCookie, Expires: sess.Expires,
	})
	return sess, nil
}

func (s *Server) clearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: s.secureCookie, MaxAge: -1,
	})
}

func (s *Server) apiLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	s.finishLogin(w, r, body.Email, body.Password, true)
}

func (s *Server) finishLogin(w http.ResponseWriter, r *http.Request, email, password string, asJSON bool) {
	acc, err := s.accounts.Authenticate(r.Context(), email, password)
	if err != nil {
		if asJSON {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		s.render(w, http.StatusUnauthorized, view{
			Page: "login", Title: "Sign in", Error: "email or password is wrong",
			OIDCEnabled: s.oidc.Enabled(), OIDCNote: s.oidcNote(),
		})
		return
	}
	sess, err := s.issue(w, acc)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	if asJSON {
		writeJSON(w, http.StatusOK, sessionJSON(sess))
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func sessionJSON(sess session) map[string]string {
	return map[string]string{
		"email": sess.Email, "role": sess.Role, "tenant_id": sess.TenantID, "csrf_token": sess.CSRF,
	}
}

func (s *Server) apiOIDC(w http.ResponseWriter, r *http.Request) {
	mode := "local"
	if s.oidc.Enabled() {
		mode = "oidc"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": s.oidc.Enabled(),
		"mode":    mode,
		"issuer":  strings.TrimSpace(s.oidc.Issuer),
	})
}

func (s *Server) apiOIDCStart(w http.ResponseWriter, r *http.Request) {
	if !s.oidc.Enabled() {
		writeJSON(w, http.StatusNotImplemented, map[string]string{"error": "oidc is not configured"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"redirect": "/auth/login"})
}

func (s *Server) oidcNote() string {
	if s.oidc.Enabled() {
		return "Sign in with your organization account, or with a local password while the migration runs."
	}
	return "Local passwords are the sign-in method. OIDC is not configured."
}

func (s *Server) apiLogout(w http.ResponseWriter, r *http.Request, sess session) {
	s.sessions.delete(sess.ID)
	s.clearCookie(w)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) apiSession(w http.ResponseWriter, r *http.Request, sess session) {
	writeJSON(w, http.StatusOK, sessionJSON(sess))
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) writeErr(w http.ResponseWriter, r *http.Request, err error) {
	status, msg := errorStatus(err)
	if status == http.StatusInternalServerError {
		log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
	}
	writeJSON(w, status, map[string]string{"error": msg})
}

func errorStatus(err error) (int, string) {
	switch {
	case errors.Is(err, plane.ErrNotFound), errors.Is(err, catalog.ErrNotFound):
		return http.StatusNotFound, "not found"
	case errors.Is(err, plane.ErrConflict), errors.Is(err, catalog.ErrConflict), errors.Is(err, accounts.ErrConflict):
		return http.StatusConflict, "conflict"
	case errors.Is(err, plane.ErrInvalid), errors.Is(err, catalog.ErrInvalid), errors.Is(err, accounts.ErrInvalid):
		return http.StatusBadRequest, "invalid"
	case errors.Is(err, audit.ErrTampered):
		return http.StatusConflict, "audit chain tampered"
	case errors.Is(err, accounts.ErrUnauthorized):
		return http.StatusUnauthorized, "unauthorized"
	case errors.Is(err, errConfirmationRequired):
		return http.StatusBadRequest, "confirmation required"
	case errors.Is(err, errUpstream):
		var uf *upstreamFailure
		if errors.As(err, &uf) {
			switch uf.Status {
			case http.StatusBadRequest:
				return http.StatusBadRequest, "invalid"
			case http.StatusNotFound:
				return http.StatusNotFound, "not found"
			case http.StatusConflict:
				return http.StatusConflict, "conflict"
			}
		}
		return http.StatusBadGateway, "upstream unavailable"
	default:
		return http.StatusInternalServerError, "internal"
	}
}
