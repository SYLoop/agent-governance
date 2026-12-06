package api

import (
	"net/http"
	"os"
	"time"

	"github.com/yansigit/agent-governance/contracts/enrolment"
)

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) caCert(w http.ResponseWriter, _ *http.Request) {
	if s.CAFile == "" {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	body, err := os.ReadFile(s.CAFile)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "ca unavailable")
		return
	}
	w.Header().Set("Content-Type", "application/x-pem-file")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (s *Server) createEnrolmentToken(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := s.auth(w, r)
	if !ok {
		return
	}
	var body struct {
		TTLSeconds int `json:"ttl_seconds"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.TTLSeconds == 0 {
		body.TTLSeconds = 900
	}
	if body.TTLSeconds < 60 || body.TTLSeconds > 24*60*60 {
		writeError(w, http.StatusBadRequest, "invalid")
		return
	}
	now := s.now()
	expires := now.Add(time.Duration(body.TTLSeconds) * time.Second)
	token, err := s.DB.CreateEnrolmentToken(r.Context(), tenantID, actor, expires, now)
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, enrolment.TokenResponse{Token: token, ExpiresAt: expires.UTC()})
}

func (s *Server) revokeCertificate(w http.ResponseWriter, r *http.Request) {
	tenantID, actor, ok := s.auth(w, r)
	if !ok {
		return
	}
	if err := s.DB.RevokeCert(r.Context(), tenantID, actor, r.PathValue("serial"), s.now()); err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
