package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/SYLoop/agent-governance/auth"
	"github.com/SYLoop/agent-governance/contracts/inventory"
	policyc "github.com/SYLoop/agent-governance/contracts/policy"
	"github.com/SYLoop/agent-governance/contracts/registry"
	"github.com/SYLoop/agent-governance/observability"
	"github.com/SYLoop/agent-governance/services/audit"
	"github.com/SYLoop/agent-governance/services/gateway"
	"github.com/SYLoop/agent-governance/services/policy"
	"github.com/SYLoop/agent-governance/services/policy/metrics"
	"github.com/SYLoop/agent-governance/services/store"
)

// Server is the control-plane HTTP API.
// X-Tenant-ID must match the tenant in the path. POST /v1/tenants is the
// bootstrap and does not take a tenant header.
// CAFile, when set, is the gateway CA certificate served at GET /v1/ca.
// Spend, when set, is the component 6 JSON API (budgets, usage, decisions).
// The control-plane binary mounts a PostgreSQL-backed ledger; the handler
// keeps an in-memory fallback for tests and dev. The same handler is what a
// spend process serves on its own port, including PATCH /v1/budgets/{id}.
// GET /healthz stays the control-plane check; the spend process serves its
// own. A nil Spend leaves these routes unregistered.
type Server struct {
	DB      *store.DB
	Metrics *metrics.Metrics
	Now     func() time.Time
	Hub     *gateway.Hub
	CAFile  string
	Spend   http.Handler
	// Events, when set, receives agent events after a successful mutation.
	// Publish errors are logged. They do not fail the HTTP request.
	Events eventPublisher
	traces traceLinks
	// Verifier, when set, checks bearer tokens (Auth0 in production) and
	// enforces routeRoles. AllowLegacyHeaders keeps header-only callers
	// working during the migration; see docs/auth-migration.md.
	Verifier           *auth.Verifier
	AllowLegacyHeaders bool
}

// NewServer returns a server. metrics may be nil; push metrics are then skipped.
func NewServer(db *store.DB, m *metrics.Metrics) *Server {
	return &Server{DB: db, Metrics: m, Hub: gateway.NewHub()}
}

// Handler routes the registry, policy, and audit APIs plus /metrics.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	handle := func(pattern string, h http.Handler) {
		mustRoute(pattern)
		mux.Handle(pattern, h)
	}
	handle("POST /v1/tenants", http.HandlerFunc(s.createTenant))
	handle("GET /v1/tenants/{tenantID}", http.HandlerFunc(s.getTenant))
	handle("POST /v1/tenants/{tenantID}/users", http.HandlerFunc(s.createUser))
	handle("GET /v1/tenants/{tenantID}/users", http.HandlerFunc(s.listUsers))
	handle("POST /v1/tenants/{tenantID}/endpoints", http.HandlerFunc(s.enrollEndpoint))
	handle("GET /v1/tenants/{tenantID}/endpoints", http.HandlerFunc(s.listEndpoints))
	handle("GET /v1/tenants/{tenantID}/endpoints/{endpointID}", http.HandlerFunc(s.getEndpoint))
	handle("POST /v1/tenants/{tenantID}/endpoints/{endpointID}/touch", http.HandlerFunc(s.touchEndpoint))
	handle("POST /v1/tenants/{tenantID}/endpoints/{endpointID}/harnesses", http.HandlerFunc(s.reportHarnesses))
	handle("GET /v1/tenants/{tenantID}/endpoints/{endpointID}/harnesses", http.HandlerFunc(s.listHarnesses))
	handle("POST /v1/tenants/{tenantID}/policies", http.HandlerFunc(s.createPolicy))
	handle("POST /v1/tenants/{tenantID}/policies/{policyID}/versions", http.HandlerFunc(s.addVersion))
	handle("GET /v1/tenants/{tenantID}/policies/{policyID}/versions/{version}", http.HandlerFunc(s.getVersion))
	handle("POST /v1/tenants/{tenantID}/policies/{policyID}/evaluate", http.HandlerFunc(s.evaluate))
	handle("POST /v1/tenants/{tenantID}/policies/{policyID}/decisions/mcp", http.HandlerFunc(s.decideMCP))
	handle("POST /v1/tenants/{tenantID}/policies/{policyID}/decisions/models", http.HandlerFunc(s.decideModels))
	handle("POST /v1/tenants/{tenantID}/endpoints/{endpointID}/decisions/mcp", http.HandlerFunc(s.decideEndpointMCP))
	handle("POST /v1/tenants/{tenantID}/endpoints/{endpointID}/decisions/models", http.HandlerFunc(s.decideEndpointModels))
	handle("POST /v1/tenants/{tenantID}/assignments", http.HandlerFunc(s.assign))
	handle("POST /v1/tenants/{tenantID}/assignments/{assignmentID}/push", http.HandlerFunc(s.push))
	handle("POST /v1/tenants/{tenantID}/policy-acks", http.HandlerFunc(s.ack))
	handle("GET /v1/tenants/{tenantID}/propagation", http.HandlerFunc(s.propagation))
	handle("GET /v1/tenants/{tenantID}/effective/{endpointID}", http.HandlerFunc(s.effective))
	handle("GET /v1/tenants/{tenantID}/audit", http.HandlerFunc(s.listAudit))
	handle("GET /v1/tenants/{tenantID}/audit/verify", http.HandlerFunc(s.verifyAudit))
	handle("GET /v1/tenants/{tenantID}/audit/export", http.HandlerFunc(s.exportAudit))
	handle("POST /v1/tenants/{tenantID}/audit", http.HandlerFunc(s.appendAudit))
	handle("POST /v1/tenants/{tenantID}/kills", http.HandlerFunc(s.engageKill))
	handle("GET /v1/tenants/{tenantID}/kills", http.HandlerFunc(s.listKills))
	handle("POST /v1/tenants/{tenantID}/kills/{killID}/release", http.HandlerFunc(s.releaseKill))
	handle("GET /v1/tenants/{tenantID}/endpoints/{endpointID}/control", http.HandlerFunc(s.control))
	handle("POST /v1/tenants/{tenantID}/endpoints/{endpointID}/kill-acks", http.HandlerFunc(s.ackKill))
	handle("POST /v1/tenants/{tenantID}/endpoints/{endpointID}/sessions", http.HandlerFunc(s.openSession))
	handle("GET /v1/tenants/{tenantID}/endpoints/{endpointID}/sessions", http.HandlerFunc(s.listSessions))
	handle("POST /v1/tenants/{tenantID}/endpoints/{endpointID}/events", http.HandlerFunc(s.ingestEvents))
	handle("GET /v1/tenants/{tenantID}/endpoints/{endpointID}/events", http.HandlerFunc(s.listEvents))
	handle("POST /v1/tenants/{tenantID}/enrolment-tokens", http.HandlerFunc(s.createEnrolmentToken))
	handle("POST /v1/tenants/{tenantID}/certificates/{serial}/revoke", http.HandlerFunc(s.revokeCertificate))
	handle("GET /healthz", http.HandlerFunc(s.health))
	handle("GET /v1/ca", http.HandlerFunc(s.caCert))
	if s.Metrics != nil {
		handle("GET /metrics", s.Metrics.Handler())
	}
	if s.Spend != nil {
		for _, pattern := range []string{
			"POST /v1/usage",
			"POST /v1/budgets",
			"GET /v1/budgets",
			"GET /v1/budgets/{id}",
			"PATCH /v1/budgets/{id}",
			"POST /v1/decisions",
			"GET /v1/rollups",
			"POST /v1/overrides",
		} {
			handle(pattern, s.Spend)
		}
	}
	return observability.Wrap("api", s.authenticate(mux))
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now().UTC()
}

func (s *Server) createTenant(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name          string `json:"name"`
		Plan          string `json:"plan"`
		RetentionDays int    `json:"retention_days"`
	}
	if !decode(w, r, &body) {
		return
	}
	tenant, err := s.DB.CreateTenant(r.Context(), actorOf(r), body.Name, body.Plan, body.RetentionDays, s.now())
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, tenant)
}

func (s *Server) getTenant(w http.ResponseWriter, r *http.Request) {
	tenantID, _, ok := s.auth(w, r)
	if !ok {
		return
	}
	tenant, err := s.DB.GetTenant(r.Context(), tenantID)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, tenant)
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := s.auth(w, r)
	if !ok {
		return
	}
	var body struct {
		Email      string `json:"email"`
		Role       string `json:"role"`
		IDPSubject string `json:"idp_subject"`
	}
	if !decode(w, r, &body) {
		return
	}
	user, err := s.DB.CreateUser(r.Context(), tenantID, actor, body.Email, body.Role, body.IDPSubject, s.now())
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, user)
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	tenantID, _, ok := s.auth(w, r)
	if !ok {
		return
	}
	users, err := s.DB.ListUsers(r.Context(), tenantID)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, users)
}

func (s *Server) enrollEndpoint(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := s.auth(w, r)
	if !ok {
		return
	}
	var body registry.NewEndpoint
	if !decode(w, r, &body) {
		return
	}
	ep, err := s.DB.EnrollEndpoint(r.Context(), tenantID, actor, body, s.now())
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, ep)
}

func (s *Server) listEndpoints(w http.ResponseWriter, r *http.Request) {
	tenantID, _, ok := s.auth(w, r)
	if !ok {
		return
	}
	eps, err := s.DB.ListEndpoints(r.Context(), tenantID)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, eps)
}

func (s *Server) getEndpoint(w http.ResponseWriter, r *http.Request) {
	tenantID, _, ok := s.auth(w, r)
	if !ok {
		return
	}
	ep, err := s.DB.GetEndpoint(r.Context(), tenantID, r.PathValue("endpointID"))
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ep)
}

func (s *Server) touchEndpoint(w http.ResponseWriter, r *http.Request) {
	tenantID, _, ok := s.auth(w, r)
	if !ok {
		return
	}
	if err := s.DB.TouchEndpoint(r.Context(), tenantID, r.PathValue("endpointID"), s.now()); err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) reportHarnesses(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := s.auth(w, r)
	if !ok {
		return
	}
	var body struct {
		Instances []registry.HarnessInput `json:"instances"`
	}
	if !decode(w, r, &body) {
		return
	}
	got, err := s.DB.ReportHarnesses(r.Context(), tenantID, actor, r.PathValue("endpointID"), body.Instances, s.now())
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

func (s *Server) listHarnesses(w http.ResponseWriter, r *http.Request) {
	tenantID, _, ok := s.auth(w, r)
	if !ok {
		return
	}
	got, err := s.DB.ListHarnesses(r.Context(), tenantID, r.PathValue("endpointID"))
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

func (s *Server) createPolicy(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := s.auth(w, r)
	if !ok {
		return
	}
	var raw json.RawMessage
	if !decode(w, r, &raw) {
		return
	}
	var meta struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	var doc policy.Document
	if err := json.Unmarshal(raw, &doc); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	rec, ver, err := s.DB.CreatePolicy(r.Context(), tenantID, actor, meta.Name, doc, s.now())
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"policy": rec, "version": ver})
}

func (s *Server) addVersion(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := s.auth(w, r)
	if !ok {
		return
	}
	var doc policy.Document
	if !decode(w, r, &doc) {
		return
	}
	ver, err := s.DB.AddPolicyVersion(r.Context(), tenantID, actor, r.PathValue("policyID"), doc, s.now())
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, ver)
}

func (s *Server) getVersion(w http.ResponseWriter, r *http.Request) {
	tenantID, _, ok := s.auth(w, r)
	if !ok {
		return
	}
	version, err := strconv.Atoi(r.PathValue("version"))
	if err != nil || version < 0 {
		writeError(w, http.StatusBadRequest, "invalid version")
		return
	}
	ver, err := s.DB.GetPolicyVersion(r.Context(), tenantID, r.PathValue("policyID"), version)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ver)
}

func (s *Server) evaluate(w http.ResponseWriter, r *http.Request) {
	tenantID, _, ok := s.auth(w, r)
	if !ok {
		return
	}
	var body struct {
		Version int           `json:"version"`
		Action  policy.Action `json:"action"`
	}
	if !decode(w, r, &body) {
		return
	}
	decision, err := s.DB.Evaluate(r.Context(), tenantID, r.PathValue("policyID"), body.Version, body.Action)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, decision)
}

func (s *Server) decideMCP(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := s.auth(w, r)
	if !ok {
		return
	}
	var body struct {
		Version  int                   `json:"version"`
		Servers  []inventory.MCPServer `json:"servers"`
		Findings []inventory.Finding   `json:"findings"`
	}
	if !decode(w, r, &body) {
		return
	}
	decision, err := s.DB.DecideMCP(r.Context(), tenantID, actor, r.PathValue("policyID"), body.Version, "", body.Servers, body.Findings, s.now())
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, decision)
}

func (s *Server) decideModels(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := s.auth(w, r)
	if !ok {
		return
	}
	var body struct {
		Version int                 `json:"version"`
		Usages  []policy.ModelUsage `json:"usages"`
	}
	if !decode(w, r, &body) {
		return
	}
	decision, err := s.DB.DecideModels(r.Context(), tenantID, actor, r.PathValue("policyID"), body.Version, "", body.Usages, s.now())
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, decision)
}

func (s *Server) decideEndpointMCP(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := s.auth(w, r)
	if !ok {
		return
	}
	var body struct {
		Servers  []inventory.MCPServer `json:"servers"`
		Findings []inventory.Finding   `json:"findings"`
	}
	if !decode(w, r, &body) {
		return
	}
	decision, err := s.DB.DecideMCPForEndpoint(r.Context(), tenantID, actor, r.PathValue("endpointID"), body.Servers, body.Findings, s.now())
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, decision)
}

func (s *Server) decideEndpointModels(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := s.auth(w, r)
	if !ok {
		return
	}
	var body struct {
		Usages []policy.ModelUsage `json:"usages"`
	}
	if !decode(w, r, &body) {
		return
	}
	decision, err := s.DB.DecideModelsForEndpoint(r.Context(), tenantID, actor, r.PathValue("endpointID"), body.Usages, s.now())
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, decision)
}

func (s *Server) assign(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := s.auth(w, r)
	if !ok {
		return
	}
	var body struct {
		PolicyID string `json:"policy_id"`
		Version  int    `json:"version"`
		Scope    string `json:"scope"`
		ScopeID  string `json:"scope_id"`
	}
	if !decode(w, r, &body) {
		return
	}
	asg, err := s.DB.Assign(r.Context(), tenantID, actor, body.PolicyID, body.Version, body.Scope, body.ScopeID, s.now())
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, asg)
}

func (s *Server) push(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := s.auth(w, r)
	if !ok {
		return
	}
	res, err := gateway.Push(r.Context(), s.DB, s.Metrics, tenantID, actor, r.PathValue("assignmentID"), s.now())
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) ack(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := s.auth(w, r)
	if !ok {
		return
	}
	var body struct {
		PushID string `json:"push_id"`
	}
	if !decode(w, r, &body) {
		return
	}
	res, err := gateway.ReceiveAck(r.Context(), s.DB, s.Metrics, tenantID, actor, body.PushID, s.now())
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) propagation(w http.ResponseWriter, r *http.Request) {
	tenantID, _, ok := s.auth(w, r)
	if !ok {
		return
	}
	got, err := s.DB.Propagation(r.Context(), tenantID)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

func (s *Server) effective(w http.ResponseWriter, r *http.Request) {
	tenantID, _, ok := s.auth(w, r)
	if !ok {
		return
	}
	got, err := s.DB.EffectiveAssignment(r.Context(), tenantID, r.PathValue("endpointID"))
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

func (s *Server) listAudit(w http.ResponseWriter, r *http.Request) {
	tenantID, _, ok := s.auth(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := store.AuditFilter{
		Actor:  q.Get("actor"),
		Action: q.Get("action"),
		Target: q.Get("target"),
	}
	if v := q.Get("since"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid since")
			return
		}
		f.SinceUnixNano = n
	}
	if v := q.Get("until"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid until")
			return
		}
		f.UntilUnixNano = n
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid limit")
			return
		}
		f.Limit = n
	}
	entries, err := s.DB.ListAudit(r.Context(), tenantID, f)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, entries)
}

func (s *Server) verifyAudit(w http.ResponseWriter, r *http.Request) {
	tenantID, _, ok := s.auth(w, r)
	if !ok {
		return
	}
	if err := s.DB.VerifyAudit(r.Context(), tenantID); err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) exportAudit(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := s.auth(w, r)
	if !ok {
		return
	}
	format := r.URL.Query().Get("format")
	body, proof, err := s.DB.ExportAudit(r.Context(), tenantID, actor, format, s.now())
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	if strings.EqualFold(format, "csv") {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	} else {
		w.Header().Set("Content-Type", "application/x-ndjson")
	}
	w.Header().Set("X-Audit-Chain-Head", proof.HeadHash)
	w.Header().Set("X-Audit-Chain-Count", strconv.Itoa(proof.Count))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (s *Server) appendAudit(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := s.auth(w, r)
	if !ok {
		return
	}
	var body struct {
		Action  string          `json:"action"`
		Target  string          `json:"target"`
		Payload json.RawMessage `json:"payload"`
	}
	if !decode(w, r, &body) {
		return
	}
	if err := s.DB.Append(r.Context(), tenantID, actor, body.Action, body.Target, body.Payload, s.now()); err != nil {
		writeStoreErr(w, err)
		return
	}
	s.emitAudit(r.Context(), tenantID, body.Action, body.Target, body.Payload)
	writeJSON(w, http.StatusCreated, map[string]bool{"ok": true})
}

func (s *Server) auth(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	pathID := r.PathValue("tenantID")
	if c, ok := auth.FromContext(r.Context()); ok {
		if c.TenantID != pathID {
			writeError(w, http.StatusForbidden, "tenant denied")
			return "", "", false
		}
		return c.TenantID, c.Subject, true
	}
	header := strings.TrimSpace(r.Header.Get("X-Tenant-ID"))
	if header == "" {
		writeError(w, http.StatusUnauthorized, "tenant required")
		return "", "", false
	}
	if header != pathID {
		writeError(w, http.StatusForbidden, "tenant denied")
		return "", "", false
	}
	return header, actorOf(r), true
}

func actorOf(r *http.Request) string {
	if c, ok := auth.FromContext(r.Context()); ok {
		return c.Subject
	}
	return strings.TrimSpace(r.Header.Get("X-Actor"))
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeStoreErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, store.ErrConflict):
		writeError(w, http.StatusConflict, "conflict")
	case errors.Is(err, store.ErrInvalid):
		writeError(w, http.StatusBadRequest, "invalid")
	case errors.Is(err, store.ErrBlocked):
		writeError(w, http.StatusConflict, "blocked")
	case errors.Is(err, audit.ErrTampered):
		writeError(w, http.StatusConflict, "audit chain tampered")
	case errors.Is(err, store.ErrTokenUsed):
		writeError(w, http.StatusConflict, "token used")
	case errors.Is(err, store.ErrTokenExpired):
		writeError(w, http.StatusUnauthorized, "token expired")
	case errors.Is(err, store.ErrTokenInvalid):
		writeError(w, http.StatusUnauthorized, "token invalid")
	case errors.Is(err, store.ErrCertRevoked):
		writeError(w, http.StatusConflict, "cert revoked")
	default:
		writeError(w, http.StatusInternalServerError, "internal")
	}
}

// Ensure the store implements the push controller the gateway calls.
var _ policyc.Controller = (*store.DB)(nil)
