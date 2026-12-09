package api

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/SYProds/agent-governance/auth"
)

// Product roles for JWT callers (contracts/rbac), plus "service" for
// machine-to-machine clients such as the endpoint agent.
var (
	public  []string // no token needed
	anyRole = []string{"admin", "approver", "viewer", "auditor", "service"}
	admin   = []string{"admin"}
	agent   = []string{"service", "admin"}
	auditor = []string{"admin", "auditor"}
	approve = []string{"admin", "approver"}
)

// routeRoles is the endpoint -> required role table. Every route Handler
// registers must be here; Handler panics otherwise, so a new route cannot
// ship without a decision. Reads are open to every role; writes are admin;
// agent traffic is service. Audit follows console/access (admin, auditor).
var routeRoles = map[string][]string{
	"GET /healthz": public,
	"GET /v1/ca":   public,
	"GET /metrics": public,

	"POST /v1/tenants":                                                    admin,
	"GET /v1/tenants/{tenantID}":                                          anyRole,
	"POST /v1/tenants/{tenantID}/users":                                   admin,
	"GET /v1/tenants/{tenantID}/users":                                    anyRole,
	"POST /v1/tenants/{tenantID}/endpoints":                               agent,
	"GET /v1/tenants/{tenantID}/endpoints":                                anyRole,
	"GET /v1/tenants/{tenantID}/endpoints/{endpointID}":                   anyRole,
	"POST /v1/tenants/{tenantID}/endpoints/{endpointID}/touch":            agent,
	"POST /v1/tenants/{tenantID}/endpoints/{endpointID}/harnesses":        agent,
	"GET /v1/tenants/{tenantID}/endpoints/{endpointID}/harnesses":         anyRole,
	"POST /v1/tenants/{tenantID}/policies":                                admin,
	"POST /v1/tenants/{tenantID}/policies/{policyID}/versions":            admin,
	"GET /v1/tenants/{tenantID}/policies/{policyID}/versions/{version}":   anyRole,
	"POST /v1/tenants/{tenantID}/policies/{policyID}/evaluate":            agent,
	"POST /v1/tenants/{tenantID}/policies/{policyID}/decisions/mcp":       agent,
	"POST /v1/tenants/{tenantID}/policies/{policyID}/decisions/models":    agent,
	"POST /v1/tenants/{tenantID}/endpoints/{endpointID}/decisions/mcp":    agent,
	"POST /v1/tenants/{tenantID}/endpoints/{endpointID}/decisions/models": agent,
	"POST /v1/tenants/{tenantID}/assignments":                             admin,
	"POST /v1/tenants/{tenantID}/assignments/{assignmentID}/push":         admin,
	"POST /v1/tenants/{tenantID}/policy-acks":                             agent,
	"GET /v1/tenants/{tenantID}/propagation":                              anyRole,
	"GET /v1/tenants/{tenantID}/effective/{endpointID}":                   anyRole,
	"GET /v1/tenants/{tenantID}/audit":                                    auditor,
	"GET /v1/tenants/{tenantID}/audit/verify":                             auditor,
	"GET /v1/tenants/{tenantID}/audit/export":                             auditor,
	"POST /v1/tenants/{tenantID}/audit":                                   agent,
	"POST /v1/tenants/{tenantID}/kills":                                   admin,
	"GET /v1/tenants/{tenantID}/kills":                                    anyRole,
	"POST /v1/tenants/{tenantID}/kills/{killID}/release":                  admin,
	"GET /v1/tenants/{tenantID}/endpoints/{endpointID}/control":           agent,
	"POST /v1/tenants/{tenantID}/endpoints/{endpointID}/kill-acks":        agent,
	"POST /v1/tenants/{tenantID}/endpoints/{endpointID}/sessions":         agent,
	"GET /v1/tenants/{tenantID}/endpoints/{endpointID}/sessions":          anyRole,
	"POST /v1/tenants/{tenantID}/endpoints/{endpointID}/events":           agent,
	"GET /v1/tenants/{tenantID}/endpoints/{endpointID}/events":            anyRole,
	"POST /v1/tenants/{tenantID}/enrolment-tokens":                        admin,
	"POST /v1/tenants/{tenantID}/certificates/{serial}/revoke":            admin,

	// Spend API (tenant in the query or body, not the path).
	"POST /v1/usage":         agent,
	"POST /v1/budgets":       admin,
	"GET /v1/budgets":        anyRole,
	"GET /v1/budgets/{id}":   anyRole,
	"PATCH /v1/budgets/{id}": admin,
	"POST /v1/decisions":     agent,
	"GET /v1/rollups":        anyRole,
	"POST /v1/overrides":     approve,
}

// Auth method labels for governance_api_auth_requests_total.
const (
	methodJWT    = "jwt"
	methodHeader = "legacy_header"
)

// authenticate runs before routing. With no Verifier every request uses the
// legacy X-Tenant-ID header (today's behavior). With a Verifier, a bearer
// token is always verified and fails closed; requests without one are
// allowed only while AllowLegacyHeaders is set (migration stage 1).
func (s *Server) authenticate(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, pattern := mux.Handler(r)
		roles, known := routeRoles[pattern]
		if !known || roles == nil {
			mux.ServeHTTP(w, r) // public route, or the mux's own 404/405
			return
		}
		raw, bearer := auth.Bearer(r)
		if s.Verifier == nil || (!bearer && s.AllowLegacyHeaders) {
			s.countAuth(methodHeader)
			mux.ServeHTTP(w, r)
			return
		}
		if !bearer {
			authError(w, http.StatusUnauthorized, "bearer token required")
			return
		}
		c, err := s.Verifier.Verify(r.Context(), raw)
		if err != nil {
			authError(w, http.StatusUnauthorized, "invalid token")
			return
		}
		if c.TenantID == "" {
			authError(w, http.StatusForbidden, "token has no tenant")
			return
		}
		if !c.HasAny(roles...) {
			authError(w, http.StatusForbidden, fmt.Sprintf("requires one of roles %v", roles))
			return
		}
		// Spend routes carry the tenant in the query; the path tenant is
		// checked in auth(). Spend bodies are not inspected here.
		if q := r.URL.Query().Get("tenant_id"); q != "" && q != c.TenantID {
			authError(w, http.StatusForbidden, "tenant denied")
			return
		}
		s.countAuth(methodJWT)
		mux.ServeHTTP(w, r.WithContext(auth.WithClaims(r.Context(), c)))
	})
}

func (s *Server) countAuth(method string) {
	if s.Metrics != nil {
		s.Metrics.AuthRequest(method)
	}
}

func authError(w http.ResponseWriter, status int, msg string) {
	if status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// mustRoute panics when a route has no entry in routeRoles.
func mustRoute(pattern string) {
	if _, ok := routeRoles[pattern]; !ok {
		panic("api: route " + pattern + " has no entry in routeRoles")
	}
}
