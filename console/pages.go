package console

import (
	"embed"
	"html/template"
	"log"
	"net/http"
	"strings"

	"github.com/yansigit/agent-governance/console/access"
	"github.com/yansigit/agent-governance/console/plane"
	"github.com/yansigit/agent-governance/contracts/rbac"
	"github.com/yansigit/agent-governance/contracts/registry"
	"github.com/yansigit/agent-governance/services/policy"
)

//go:embed web/pages.html web/app.css
var webFS embed.FS

type pageSet struct {
	t *template.Template
}

func parsePages() (*pageSet, error) {
	t, err := template.ParseFS(webFS, "web/pages.html")
	if err != nil {
		return nil, err
	}
	return &pageSet{t: t}, nil
}

type endpointRow struct {
	registry.Endpoint
	Harnesses []registry.HarnessInstance
}

type policyDetail struct {
	plane.Policy
	Versions []plane.Version
}

type view struct {
	Title        string
	Page         string
	Email        string
	Role         string
	TenantID     string
	CSRF         string
	SignedIn     bool
	Error        string
	CanWritePol  bool
	CanDecide    bool
	CanKill      bool
	CanAudit     bool
	OIDCEnabled  bool
	OIDCNote     string
	Endpoints    []endpointRow
	Servers      any
	Findings     any
	Policies     []plane.Policy
	Policy       *policyDetail
	Approvals    any
	AuditRows    []auditJSON
	AuditActor   string
	AuditAction  string
	AuditTarget  string
	VerifyState  string
	VerifyDetail string
	Spend        spendJSON
	Kill         any
}

func (s *Server) shell(sess session, page, title string) view {
	role, _ := rbac.Parse(sess.Role)
	return view{
		Title: title, Page: page, Email: sess.Email, Role: sess.Role, TenantID: sess.TenantID,
		CSRF: sess.CSRF, SignedIn: sess.ID != "",
		CanWritePol: access.Allows(role, access.PolicyWrite),
		CanDecide:   access.Allows(role, access.ApprovalDecide),
		CanKill:     access.Allows(role, access.KillWrite),
		CanAudit:    access.Allows(role, access.AuditRead),
		OIDCEnabled: s.oidc.Enabled(), OIDCNote: s.oidcNote(),
	}
}

func (s *Server) render(w http.ResponseWriter, status int, v view) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := s.pages.t.ExecuteTemplate(w, "page", v); err != nil {
		log.Printf("render %s: %v", v.Page, err)
	}
}

func (s *Server) serveCSS(w http.ResponseWriter, r *http.Request) {
	b, err := webFS.ReadFile("web/app.css")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}

func (s *Server) pageLogin(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.current(r); ok {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	s.render(w, http.StatusOK, view{Page: "login", Title: "Sign in", OIDCEnabled: s.oidc.Enabled(), OIDCNote: s.oidcNote()})
}

func (s *Server) pageLoginPost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.render(w, http.StatusBadRequest, view{Page: "login", Title: "Sign in", Error: "invalid form", OIDCNote: s.oidcNote()})
		return
	}
	s.finishLogin(w, r, r.FormValue("email"), r.FormValue("password"), false)
}

func (s *Server) pageLogout(w http.ResponseWriter, r *http.Request, sess session) {
	s.sessions.delete(sess.ID)
	s.clearCookie(w)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (s *Server) pageInventory(w http.ResponseWriter, r *http.Request, sess session) {
	v, err := s.inventoryView(r, sess)
	if err != nil {
		s.renderErr(w, r, sess, err)
		return
	}
	s.render(w, http.StatusOK, v)
}

func (s *Server) inventoryView(r *http.Request, sess session) (view, error) {
	eps, err := s.plane.ListEndpoints(r.Context(), sess.TenantID)
	if err != nil {
		return view{}, err
	}
	v := s.shell(sess, "inventory", "Inventory")
	v.Endpoints = make([]endpointRow, 0, len(eps))
	for _, ep := range eps {
		hs, err := s.plane.ListHarnesses(r.Context(), sess.TenantID, ep.ID)
		if err != nil {
			return view{}, err
		}
		v.Endpoints = append(v.Endpoints, endpointRow{Endpoint: ep, Harnesses: hs})
	}
	return v, nil
}

func (s *Server) pageMCP(w http.ResponseWriter, r *http.Request, sess session) {
	v := s.shell(sess, "mcp", "MCP servers")
	v.Servers = s.catalog.Servers(sess.TenantID)
	v.Findings = s.catalog.Findings(sess.TenantID)
	s.render(w, http.StatusOK, v)
}

func (s *Server) pagePolicies(w http.ResponseWriter, r *http.Request, sess session) {
	v, err := s.policiesView(r, sess, "")
	if err != nil {
		s.renderErr(w, r, sess, err)
		return
	}
	s.render(w, http.StatusOK, v)
}

func (s *Server) pagePolicy(w http.ResponseWriter, r *http.Request, sess session) {
	v, err := s.policiesView(r, sess, r.PathValue("id"))
	if err != nil {
		s.renderErr(w, r, sess, err)
		return
	}
	s.render(w, http.StatusOK, v)
}

func (s *Server) policiesView(r *http.Request, sess session, id string) (view, error) {
	list, err := s.plane.ListPolicies(r.Context(), sess.TenantID)
	if err != nil {
		return view{}, err
	}
	v := s.shell(sess, "policies", "Policies")
	v.Policies = list
	if id == "" {
		return v, nil
	}
	pol, vers, err := s.plane.GetPolicy(r.Context(), sess.TenantID, id)
	if err != nil {
		return view{}, err
	}
	v.Page = "policy"
	v.Title = pol.Name
	v.Policy = &policyDetail{Policy: pol, Versions: vers}
	return v, nil
}

func (s *Server) pageCreatePolicy(w http.ResponseWriter, r *http.Request, sess session) {
	name, doc, ok := policyFromForm(r)
	if !ok || strings.TrimSpace(name) == "" {
		v, err := s.policiesView(r, sess, "")
		if err != nil {
			s.renderErr(w, r, sess, err)
			return
		}
		v.Error = "A policy needs a name, an effect, and a command class."
		s.render(w, http.StatusBadRequest, v)
		return
	}
	pol, _, err := s.plane.CreatePolicy(r.Context(), sess.TenantID, sess.Email, name, doc, s.clock())
	if err != nil {
		s.renderErr(w, r, sess, err)
		return
	}
	http.Redirect(w, r, "/policies/"+pol.ID, http.StatusSeeOther)
}

func (s *Server) pageAddVersion(w http.ResponseWriter, r *http.Request, sess session) {
	_, doc, ok := policyFromForm(r)
	if !ok {
		v, err := s.policiesView(r, sess, r.PathValue("id"))
		if err != nil {
			s.renderErr(w, r, sess, err)
			return
		}
		v.Error = "A version needs an effect and a command class."
		s.render(w, http.StatusBadRequest, v)
		return
	}
	if _, err := s.plane.AddPolicyVersion(r.Context(), sess.TenantID, sess.Email, r.PathValue("id"), doc, s.clock()); err != nil {
		s.renderErr(w, r, sess, err)
		return
	}
	http.Redirect(w, r, "/policies/"+r.PathValue("id"), http.StatusSeeOther)
}

func policyFromForm(r *http.Request) (string, policy.Document, bool) {
	if err := r.ParseForm(); err != nil {
		return "", policy.Document{}, false
	}
	name := strings.TrimSpace(r.FormValue("name"))
	effect := policy.Effect(strings.TrimSpace(r.FormValue("effect")))
	class := strings.TrimSpace(r.FormValue("command_class"))
	tool := strings.TrimSpace(r.FormValue("tool"))
	fallback := policy.Effect(strings.TrimSpace(r.FormValue("default")))
	if class == "" || (effect != policy.EffectAllow && effect != policy.EffectDeny && effect != policy.EffectHold) {
		return "", policy.Document{}, false
	}
	if fallback == "" {
		fallback = policy.EffectDeny
	}
	doc := policy.Document{
		Default: fallback,
		Rules:   []policy.Rule{{Effect: effect, CommandClass: class, Tool: tool}},
	}
	return name, doc, true
}

func (s *Server) pageApprovals(w http.ResponseWriter, r *http.Request, sess session) {
	v := s.shell(sess, "approvals", "Approvals")
	v.Approvals = s.catalog.Approvals(sess.TenantID)
	s.render(w, http.StatusOK, v)
}

func (s *Server) pageDecide(w http.ResponseWriter, r *http.Request, sess session) {
	if err := r.ParseForm(); err != nil {
		s.renderErr(w, r, sess, plane.ErrInvalid)
		return
	}
	if _, err := s.decide(r, sess, r.PathValue("id"), r.FormValue("decision"), r.FormValue("note")); err != nil {
		s.renderErr(w, r, sess, err)
		return
	}
	http.Redirect(w, r, "/approvals", http.StatusSeeOther)
}

func (s *Server) pageAudit(w http.ResponseWriter, r *http.Request, sess session) {
	v, err := s.auditView(r, sess, "", "")
	if err != nil {
		s.renderErr(w, r, sess, err)
		return
	}
	s.render(w, http.StatusOK, v)
}

func (s *Server) pageVerify(w http.ResponseWriter, r *http.Request, sess session) {
	state, detail := "ok", "Chain verified"
	status := http.StatusOK
	if err := s.plane.VerifyAudit(r.Context(), sess.TenantID); err != nil {
		state, detail = "bad", "Verification failed"
		status = http.StatusConflict
		if !isTamper(err) {
			s.renderErr(w, r, sess, err)
			return
		}
	}
	v, err := s.auditView(r, sess, state, detail)
	if err != nil {
		s.renderErr(w, r, sess, err)
		return
	}
	s.render(w, status, v)
}

func (s *Server) auditView(r *http.Request, sess session, state, detail string) (view, error) {
	f, err := auditQuery(r)
	if err != nil {
		return view{}, err
	}
	entries, err := s.plane.ListAudit(r.Context(), sess.TenantID, f)
	if err != nil {
		return view{}, err
	}
	v := s.shell(sess, "audit", "Audit")
	v.AuditRows = auditViews(entries)
	v.AuditActor = r.URL.Query().Get("actor")
	v.AuditAction = r.URL.Query().Get("action")
	v.AuditTarget = r.URL.Query().Get("target")
	v.VerifyState = state
	v.VerifyDetail = detail
	return v, nil
}

func (s *Server) pageExport(w http.ResponseWriter, r *http.Request, sess session) {
	if err := r.ParseForm(); err != nil {
		s.renderErr(w, r, sess, plane.ErrInvalid)
		return
	}
	format := r.FormValue("format")
	body, proof, err := s.plane.ExportAudit(r.Context(), sess.TenantID, sess.Email, format, s.clock())
	if err != nil {
		if isTamper(err) {
			v, viewErr := s.auditView(r, sess, "bad", "Verification failed")
			if viewErr != nil {
				s.renderErr(w, r, sess, viewErr)
				return
			}
			s.render(w, http.StatusConflict, v)
			return
		}
		s.renderErr(w, r, sess, err)
		return
	}
	writeExport(w, format, body, proof)
}

func (s *Server) pageSpend(w http.ResponseWriter, r *http.Request, sess session) {
	v := s.shell(sess, "spend", "Spend")
	v.Spend = s.spendView(r, sess.TenantID)
	s.render(w, http.StatusOK, v)
}

func (s *Server) pageKill(w http.ResponseWriter, r *http.Request, sess session) {
	v := s.shell(sess, "kill", "Kill switch")
	v.Kill = s.catalog.Kill(sess.TenantID)
	s.render(w, http.StatusOK, v)
}

func (s *Server) pageKillPost(w http.ResponseWriter, r *http.Request, sess session) {
	if err := r.ParseForm(); err != nil {
		s.renderErr(w, r, sess, plane.ErrInvalid)
		return
	}
	engaged := r.FormValue("engaged") == "true"
	if _, err := s.setKill(r, sess, engaged, r.FormValue("scope"), r.FormValue("scope_id"), r.FormValue("note")); err != nil {
		s.renderErr(w, r, sess, err)
		return
	}
	http.Redirect(w, r, "/kill-switch", http.StatusSeeOther)
}

func (s *Server) renderErr(w http.ResponseWriter, r *http.Request, sess session, err error) {
	status, msg := errorStatus(err)
	v := s.shell(sess, "forbidden", "Error")
	v.Error = msg
	s.render(w, status, v)
}

func isTamper(err error) bool {
	status, _ := errorStatus(err)
	return status == http.StatusConflict && err != nil && errorStatusMessage(err) == "audit chain tampered"
}

func errorStatusMessage(err error) string {
	_, msg := errorStatus(err)
	return msg
}
