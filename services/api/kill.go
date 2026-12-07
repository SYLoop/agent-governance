package api

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/yansigit/agent-governance/contracts/control"
	"github.com/yansigit/agent-governance/observability"
)

func (s *Server) engageKill(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := s.auth(w, r)
	if !ok {
		return
	}
	var body struct {
		Scope   string `json:"scope"`
		ScopeID string `json:"scope_id"`
		Reason  string `json:"reason"`
	}
	if !decode(w, r, &body) {
		return
	}
	cmd, eps, err := s.DB.EngageKill(r.Context(), tenantID, actor, body.Scope, body.ScopeID, body.Reason, s.now())
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	s.stampKill(r.Context(), &cmd)
	s.Hub.Notify(eps...)
	s.emitKill(r.Context(), tenantID, "engage", cmd.ID, cmd.Scope, cmd.ScopeID)
	observability.RecordKillEvent(r.Context(), "engage")
	observability.Info(r.Context(), "kill switch engaged", "scope", cmd.Scope, "command_id", cmd.ID)
	writeJSON(w, http.StatusOK, cmd)
}

func (s *Server) listKills(w http.ResponseWriter, r *http.Request) {
	tenantID, _, ok := s.auth(w, r)
	if !ok {
		return
	}
	got, err := s.DB.ListKills(r.Context(), tenantID)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

func (s *Server) releaseKill(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := s.auth(w, r)
	if !ok {
		return
	}
	cmd, eps, err := s.DB.ReleaseKill(r.Context(), tenantID, actor, r.PathValue("killID"), s.now())
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	s.Hub.Notify(eps...)
	s.emitKill(r.Context(), tenantID, "release", cmd.ID, cmd.Scope, cmd.ScopeID)
	observability.RecordKillEvent(r.Context(), "release")
	observability.Info(r.Context(), "kill switch released", "command_id", cmd.ID)
	writeJSON(w, http.StatusOK, cmd)
}

func (s *Server) control(w http.ResponseWriter, r *http.Request) {
	tenantID, _, ok := s.auth(w, r)
	if !ok {
		return
	}
	wait, ok := parseWait(w, r)
	if !ok {
		return
	}
	endpointID := r.PathValue("endpointID")
	seen := s.Hub.Generation(endpointID)
	view, err := s.DB.ControlView(r.Context(), tenantID, endpointID)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	if len(view.Commands) == 0 && len(view.Blocks) == 0 && wait > 0 {
		ctx, cancel := context.WithTimeout(r.Context(), wait)
		_ = s.Hub.Wait(ctx, endpointID, seen)
		cancel()
		if r.Context().Err() != nil {
			return
		}
		view, err = s.DB.ControlView(r.Context(), tenantID, endpointID)
		if err != nil {
			writeStoreErr(w, err)
			return
		}
	}
	s.attachTraces(&view)
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) ackKill(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := s.auth(w, r)
	if !ok {
		return
	}
	var body control.AckRequest
	if !decode(w, r, &body) {
		return
	}
	ack, err := s.DB.AckKill(r.Context(), tenantID, actor, r.PathValue("endpointID"), body.CommandID, body.StoppedSessionIDs, body.StoppedAt, s.now())
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	if ack.First {
		observability.RecordKillPropagation(r.Context(), ack.Seconds)
	}
	observability.RecordKillEvent(r.Context(), "ack")
	observability.Info(r.Context(), "kill switch acked", "command_id", ack.CommandID, "endpoint_id", ack.EndpointID)
	writeJSON(w, http.StatusOK, ack)
}

func (s *Server) openSession(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := s.auth(w, r)
	if !ok {
		return
	}
	var body struct {
		Family string `json:"family"`
	}
	if !decode(w, r, &body) {
		return
	}
	sess, err := s.DB.OpenSession(r.Context(), tenantID, actor, r.PathValue("endpointID"), body.Family, s.now())
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sess)
}

func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	tenantID, _, ok := s.auth(w, r)
	if !ok {
		return
	}
	got, err := s.DB.ListSessions(r.Context(), tenantID, r.PathValue("endpointID"))
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

func (s *Server) ingestEvents(w http.ResponseWriter, r *http.Request) {
	tenantID, _, ok := s.auth(w, r)
	if !ok {
		return
	}
	var body struct {
		Events []control.Event `json:"events"`
	}
	if !decode(w, r, &body) {
		return
	}
	n, err := s.DB.IngestEvents(r.Context(), tenantID, r.PathValue("endpointID"), body.Events, s.now())
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]int{"stored": n})
}

func (s *Server) listEvents(w http.ResponseWriter, r *http.Request) {
	tenantID, _, ok := s.auth(w, r)
	if !ok {
		return
	}
	limit := 0
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid limit")
			return
		}
		limit = n
	}
	got, err := s.DB.ListEvents(r.Context(), tenantID, r.PathValue("endpointID"), limit)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

func parseWait(w http.ResponseWriter, r *http.Request) (time.Duration, bool) {
	const maxWait = 20 * time.Second
	v := r.URL.Query().Get("wait_ms")
	if v == "" {
		return 5 * time.Second, true
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 || n > int(maxWait/time.Millisecond) {
		writeError(w, http.StatusBadRequest, "invalid wait_ms")
		return 0, false
	}
	return time.Duration(n) * time.Millisecond, true
}
