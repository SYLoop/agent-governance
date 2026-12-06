package console

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/yansigit/agent-governance/console/catalog"
	"github.com/yansigit/agent-governance/console/plane"
	"github.com/yansigit/agent-governance/contracts/inventory"
	"github.com/yansigit/agent-governance/contracts/spend"
	"github.com/yansigit/agent-governance/services/audit"
	"github.com/yansigit/agent-governance/services/policy"
)

type auditJSON struct {
	ID          string          `json:"id"`
	ChainSeq    int64           `json:"chain_seq"`
	TSUnixNano  int64           `json:"ts_unix_nano"`
	Actor       string          `json:"actor"`
	Action      string          `json:"action"`
	Target      string          `json:"target"`
	Payload     json.RawMessage `json:"payload"`
	PrevHash    string          `json:"prev_hash"`
	Hash        string          `json:"hash"`
	PayloadText string          `json:"-"`
}

type spendJSON struct {
	Connected bool           `json:"connected"`
	Note      string         `json:"note"`
	Statuses  []spend.Status `json:"statuses"`
}

func (s *Server) apiEndpoints(w http.ResponseWriter, r *http.Request, sess session) {
	got, err := s.plane.ListEndpoints(r.Context(), sess.TenantID)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

func (s *Server) apiHarnesses(w http.ResponseWriter, r *http.Request, sess session) {
	got, err := s.plane.ListHarnesses(r.Context(), sess.TenantID, r.PathValue("id"))
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

func (s *Server) apiMCPServers(w http.ResponseWriter, r *http.Request, sess session) {
	writeJSON(w, http.StatusOK, s.catalog.Servers(sess.TenantID))
}

func (s *Server) apiMCPFindings(w http.ResponseWriter, r *http.Request, sess session) {
	writeJSON(w, http.StatusOK, s.catalog.Findings(sess.TenantID))
}

func (s *Server) apiIngest(w http.ResponseWriter, r *http.Request, sess session) {
	var body struct {
		EndpointID string           `json:"endpoint_id"`
		Report     inventory.Report `json:"report"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := s.catalog.Ingest(sess.TenantID, body.EndpointID, body.Report); err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"servers":  len(s.catalog.Servers(sess.TenantID)),
		"findings": len(s.catalog.Findings(sess.TenantID)),
	})
}

func (s *Server) apiPolicies(w http.ResponseWriter, r *http.Request, sess session) {
	got, err := s.plane.ListPolicies(r.Context(), sess.TenantID)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

func (s *Server) apiPolicy(w http.ResponseWriter, r *http.Request, sess session) {
	pol, vers, err := s.plane.GetPolicy(r.Context(), sess.TenantID, r.PathValue("id"))
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"policy": pol, "versions": vers})
}

func (s *Server) apiCreatePolicy(w http.ResponseWriter, r *http.Request, sess session) {
	name, doc, ok := decodePolicy(w, r, true)
	if !ok {
		return
	}
	pol, ver, err := s.plane.CreatePolicy(r.Context(), sess.TenantID, sess.Email, name, doc, s.clock())
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"policy": pol, "version": ver})
}

func (s *Server) apiAddVersion(w http.ResponseWriter, r *http.Request, sess session) {
	_, doc, ok := decodePolicy(w, r, false)
	if !ok {
		return
	}
	ver, err := s.plane.AddPolicyVersion(r.Context(), sess.TenantID, sess.Email, r.PathValue("id"), doc, s.clock())
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, ver)
}

func decodePolicy(w http.ResponseWriter, r *http.Request, needName bool) (string, policy.Document, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	var raw json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return "", policy.Document{}, false
	}
	var meta struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return "", policy.Document{}, false
	}
	var doc policy.Document
	if err := json.Unmarshal(raw, &doc); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return "", policy.Document{}, false
	}
	if needName && strings.TrimSpace(meta.Name) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
		return "", policy.Document{}, false
	}
	return meta.Name, doc, true
}

func (s *Server) apiApprovals(w http.ResponseWriter, r *http.Request, sess session) {
	writeJSON(w, http.StatusOK, s.catalog.Approvals(sess.TenantID))
}

func (s *Server) apiDecide(w http.ResponseWriter, r *http.Request, sess session) {
	var body struct {
		Decision string `json:"decision"`
		Note     string `json:"note"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	got, err := s.decide(r, sess, r.PathValue("id"), body.Decision, body.Note)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

func (s *Server) decide(r *http.Request, sess session, id, decision, note string) (catalog.Approval, error) {
	got, err := s.catalog.Decide(sess.TenantID, id, decision, note, sess.Email, s.clock())
	if err != nil {
		return catalog.Approval{}, err
	}
	payload, err := json.Marshal(map[string]any{
		"decision": decision, "note": got.Note, "command_class": got.CommandClass, "status": got.Status,
	})
	if err != nil {
		return catalog.Approval{}, err
	}
	if err := s.plane.AppendAudit(r.Context(), sess.TenantID, sess.Email, "approval.decide", got.ID, payload, s.clock()); err != nil {
		return catalog.Approval{}, err
	}
	return got, nil
}

func (s *Server) apiAudit(w http.ResponseWriter, r *http.Request, sess session) {
	f, err := auditQuery(r)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	entries, err := s.plane.ListAudit(r.Context(), sess.TenantID, f)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, auditViews(entries))
}

func auditQuery(r *http.Request) (plane.AuditFilter, error) {
	q := r.URL.Query()
	f := plane.AuditFilter{Actor: q.Get("actor"), Action: q.Get("action"), Target: q.Get("target")}
	if v := q.Get("since"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return plane.AuditFilter{}, plane.ErrInvalid
		}
		f.SinceUnixNano = n
	}
	if v := q.Get("until"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return plane.AuditFilter{}, plane.ErrInvalid
		}
		f.UntilUnixNano = n
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return plane.AuditFilter{}, plane.ErrInvalid
		}
		f.Limit = n
	}
	return f, nil
}

func auditViews(entries []audit.Entry) []auditJSON {
	out := make([]auditJSON, 0, len(entries))
	for _, e := range entries {
		payload := json.RawMessage(e.Payload)
		text := string(e.Payload)
		if !json.Valid(e.Payload) {
			raw, _ := json.Marshal(text)
			payload = raw
		}
		out = append(out, auditJSON{
			ID: e.ID, ChainSeq: e.ChainSeq, TSUnixNano: e.TSUnixNano, Actor: e.Actor,
			Action: e.Action, Target: e.Target, Payload: payload, PayloadText: text,
			PrevHash: audit.Hex(e.PrevHash), Hash: audit.Hex(e.Hash),
		})
	}
	return out
}

func (s *Server) apiVerify(w http.ResponseWriter, r *http.Request, sess session) {
	err := s.plane.VerifyAudit(r.Context(), sess.TenantID)
	if errors.Is(err, audit.ErrTampered) {
		writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "error": "audit chain tampered"})
		return
	}
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) apiExport(w http.ResponseWriter, r *http.Request, sess session) {
	format := r.URL.Query().Get("format")
	body, proof, err := s.plane.ExportAudit(r.Context(), sess.TenantID, sess.Email, format, s.clock())
	if errors.Is(err, audit.ErrTampered) {
		writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "error": "audit chain tampered"})
		return
	}
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeExport(w, format, body, proof)
}

func writeExport(w http.ResponseWriter, format string, body []byte, proof audit.Proof) {
	if strings.EqualFold(format, "csv") {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="audit.csv"`)
	} else {
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.Header().Set("Content-Disposition", `attachment; filename="audit.jsonl"`)
	}
	w.Header().Set("X-Audit-Chain-Head", proof.HeadHash)
	w.Header().Set("X-Audit-Chain-Count", strconv.Itoa(proof.Count))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (s *Server) apiSpend(w http.ResponseWriter, r *http.Request, sess session) {
	writeJSON(w, http.StatusOK, s.spendView(r, sess.TenantID))
}

func (s *Server) spendView(r *http.Request, tenantID string) spendJSON {
	const note = "Spend tracking lives in its own service. This process has no ledger wired in, so amounts are not metered."
	if s.spend == nil {
		return spendJSON{Note: note, Statuses: []spend.Status{}}
	}
	st, err := s.spend.Status(r.Context(), tenantID, "tenant", tenantID, "month")
	if err != nil {
		return spendJSON{Note: note, Statuses: []spend.Status{}}
	}
	return spendJSON{Connected: true, Statuses: []spend.Status{st}}
}

func (s *Server) apiKill(w http.ResponseWriter, r *http.Request, sess session) {
	writeJSON(w, http.StatusOK, s.catalog.Kill(sess.TenantID))
}

func (s *Server) apiKillPost(w http.ResponseWriter, r *http.Request, sess session) {
	var body struct {
		Engaged bool   `json:"engaged"`
		Scope   string `json:"scope"`
		ScopeID string `json:"scope_id"`
		Note    string `json:"note"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	state, err := s.setKill(r, sess, body.Engaged, body.Scope, body.ScopeID, body.Note)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) setKill(r *http.Request, sess session, engaged bool, scope, scopeID, note string) (catalog.KillState, error) {
	state, err := s.catalog.SetKill(sess.TenantID, catalog.KillState{
		Engaged: engaged, Scope: scope, ScopeID: scopeID, Note: strings.TrimSpace(note),
		Actor: sess.Email, At: s.clock(),
	})
	if err != nil {
		return catalog.KillState{}, err
	}
	action := "kill.release"
	if engaged {
		action = "kill.engage"
	}
	payload, err := json.Marshal(map[string]any{
		"engaged": engaged, "scope": state.Scope, "scope_id": state.ScopeID, "note": state.Note,
	})
	if err != nil {
		return catalog.KillState{}, err
	}
	target := state.Scope + ":" + state.ScopeID
	if err := s.plane.AppendAudit(r.Context(), sess.TenantID, sess.Email, action, target, payload, s.clock()); err != nil {
		return catalog.KillState{}, err
	}
	return state, nil
}

func (s *Server) apiCreateAccount(w http.ResponseWriter, r *http.Request, sess session) {
	var body struct {
		Email      string `json:"email"`
		Role       string `json:"role"`
		Password   string `json:"password"`
		IDPSubject string `json:"idp_subject"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	acc, err := s.accounts.Create(r.Context(), sess.TenantID, body.Email, body.Role, body.Password, body.IDPSubject)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{
		"id": acc.ID, "email": acc.Email, "role": acc.Role, "tenant_id": acc.TenantID, "idp_subject": acc.IDPSubject,
	})
}
