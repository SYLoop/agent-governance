package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/yansigit/agent-governance/contracts/control"
	"github.com/yansigit/agent-governance/endpoint/agent/stream"
)

func (a *Agent) handleStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Family string `json:"family"`
		PID    int    `json:"pid"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.PID != 0 {
		if _, err := processStamp(body.PID); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid")
			return
		}
	}
	if tenant, endpoint := a.table.Blocked(); tenant || endpoint {
		writeErr(w, http.StatusConflict, "blocked")
		return
	}
	var sess control.Session
	status, err := a.do(r.Context(), http.MethodPost, a.sessionURL(), map[string]string{"family": body.Family}, &sess)
	if err != nil {
		if status == http.StatusConflict {
			a.sync(r.Context())
			writeErr(w, http.StatusConflict, "blocked")
			return
		}
		writeErr(w, http.StatusServiceUnavailable, "control plane unavailable")
		return
	}
	if err := a.table.StartProcess(sess.ID, sess.Family, sess.StartedAt, body.PID); err != nil {
		if errors.Is(err, ErrInvalid) {
			writeErr(w, http.StatusBadRequest, "invalid")
			return
		}
		writeErr(w, http.StatusConflict, "blocked")
		return
	}
	payload, err := json.Marshal(map[string]string{"family": sess.Family, "session_id": sess.ID})
	if err == nil {
		_ = a.enqueue(control.Event{
			SessionID: sess.ID, Kind: control.EventSessionStart, Payload: payload, OccurredAt: time.Now().UTC(),
		})
	}
	writeJSON(w, http.StatusCreated, sess)
}

func (a *Agent) sync(ctx context.Context) {
	var view control.View
	if _, err := a.do(ctx, http.MethodGet, a.controlURL(0), nil, &view); err != nil {
		return
	}
	a.apply(view)
}

func (a *Agent) handleSessions(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, a.table.List())
}

func (a *Agent) handleStatus(w http.ResponseWriter, _ *http.Request) {
	tenant, endpoint := a.table.Blocked()
	sessions := a.table.List()
	if sessions == nil {
		sessions = []LocalSession{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"blocked_tenant":   tenant,
		"blocked_endpoint": endpoint,
		"buffered":         a.buf.Len(),
		"sessions":         sessions,
	})
}

func (a *Agent) handleEvent(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SessionID string          `json:"session_id"`
		Kind      string          `json:"kind"`
		Payload   json.RawMessage `json:"payload"`
	}
	if !decode(w, r, &body) {
		return
	}
	if !control.ValidKind(body.Kind) {
		writeErr(w, http.StatusBadRequest, "invalid")
		return
	}
	err := a.enqueue(control.Event{
		SessionID: body.SessionID, Kind: body.Kind, Payload: body.Payload, OccurredAt: time.Now().UTC(),
	})
	if errors.Is(err, stream.ErrBackpressure) {
		writeErr(w, http.StatusTooManyRequests, "backpressure")
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"buffered": a.buf.Len()})
}

func (a *Agent) handleStop(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Scope     string `json:"scope"`
		SessionID string `json:"session_id"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Scope == "" {
		body.Scope = control.ScopeEndpoint
	}
	stopped, err := a.stopLocal(body.Scope, body.SessionID)
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if errors.Is(err, ErrInvalid) {
		writeErr(w, http.StatusBadRequest, "invalid")
		return
	}
	if err != nil {
		writeErr(w, http.StatusTooManyRequests, "backpressure")
		return
	}
	if stopped == nil {
		stopped = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"stopped_session_ids": stopped})
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
