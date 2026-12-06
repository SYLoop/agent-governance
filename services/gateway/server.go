package gateway

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"time"

	"github.com/yansigit/agent-governance/contracts/enrolment"
	"github.com/yansigit/agent-governance/contracts/registry"
	"github.com/yansigit/agent-governance/services/store"
)

// DefaultCertTTL is the lifetime of an endpoint client certificate.
const DefaultCertTTL = 90 * 24 * time.Hour

// Directory is the enrolment store. *store.DB implements it.
type Directory interface {
	EnrolWithToken(ctx context.Context, token string, in registry.NewEndpoint, now time.Time, issue func(tenantID, endpointID string) (store.IssuedCert, error)) (registry.Endpoint, store.IssuedCert, error)
	ActiveCert(ctx context.Context, tenantID, endpointID, serial string, now time.Time) (string, error)
	RevokeCert(ctx context.Context, tenantID, actor, serial string, now time.Time) error
	RotateCert(ctx context.Context, tenantID, actor, endpointID, oldSerial string, now time.Time, issue func() (store.IssuedCert, error)) (store.IssuedCert, error)
	TouchEndpoint(ctx context.Context, tenantID, endpointID string, at time.Time) error
}

// Channel is the endpoint HTTPS server. Enrolment takes a one-time token.
// Every later call requires a client certificate signed by CA.
type Channel struct {
	CA      *Authority
	DB      Directory
	Now     func() time.Time
	CertTTL time.Duration
}

// Handler routes enrolment, heartbeat, and certificate rotation.
func (c *Channel) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", c.health)
	mux.HandleFunc("POST /v1/enrol", c.enrol)
	mux.HandleFunc("POST /v1/heartbeat", c.heartbeat)
	mux.HandleFunc("POST /v1/certificates/rotate", c.rotate)
	return mux
}

func (c *Channel) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now().UTC()
}

func (c *Channel) ttl() time.Duration {
	if c.CertTTL > 0 {
		return c.CertTTL
	}
	return DefaultCertTTL
}

func (c *Channel) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (c *Channel) enrol(w http.ResponseWriter, r *http.Request) {
	var body enrolment.EnrolRequest
	if !decode(w, r, &body) {
		return
	}
	var signed ClientMaterial
	ep, _, err := c.DB.EnrolWithToken(r.Context(), body.Token, registry.NewEndpoint{
		Hostname: body.Hostname, OS: body.OS, EndpointVersion: body.EndpointVersion,
	}, c.now(), func(tenantID, endpointID string) (store.IssuedCert, error) {
		var issueErr error
		signed, issueErr = c.CA.IssueClient(tenantID, endpointID, c.now(), c.ttl())
		if issueErr != nil {
			return store.IssuedCert{}, issueErr
		}
		return store.IssuedCert{Serial: signed.Serial, NotBefore: signed.NotBefore, NotAfter: signed.NotAfter}, nil
	})
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, enrolment.EnrolResponse{
		EndpointID: ep.ID,
		TenantID:   ep.TenantID,
		Serial:     signed.Serial,
		CertPEM:    string(signed.CertPEM),
		KeyPEM:     string(signed.KeyPEM),
		CACertPEM:  string(c.CA.PEM),
		NotAfter:   signed.NotAfter,
	})
}

func (c *Channel) heartbeat(w http.ResponseWriter, r *http.Request) {
	tenantID, endpointID, serial, ok := c.peer(w, r)
	if !ok {
		return
	}
	if _, err := c.DB.ActiveCert(r.Context(), tenantID, endpointID, serial, c.now()); err != nil {
		writeStoreError(w, err)
		return
	}
	if err := c.DB.TouchEndpoint(r.Context(), tenantID, endpointID, c.now()); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, enrolment.HeartbeatResponse{OK: true, EndpointID: endpointID, TenantID: tenantID})
}

func (c *Channel) rotate(w http.ResponseWriter, r *http.Request) {
	tenantID, endpointID, serial, ok := c.peer(w, r)
	if !ok {
		return
	}
	var signed ClientMaterial
	issued, err := c.DB.RotateCert(r.Context(), tenantID, "endpoint", endpointID, serial, c.now(), func() (store.IssuedCert, error) {
		var issueErr error
		signed, issueErr = c.CA.IssueClient(tenantID, endpointID, c.now(), c.ttl())
		if issueErr != nil {
			return store.IssuedCert{}, issueErr
		}
		return store.IssuedCert{Serial: signed.Serial, NotBefore: signed.NotBefore, NotAfter: signed.NotAfter}, nil
	})
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, enrolment.EnrolResponse{
		EndpointID: endpointID,
		TenantID:   tenantID,
		Serial:     issued.Serial,
		CertPEM:    string(signed.CertPEM),
		KeyPEM:     string(signed.KeyPEM),
		CACertPEM:  string(c.CA.PEM),
		NotAfter:   signed.NotAfter,
	})
}

// peer reports the authenticated endpoint. On failure it has already written the response.
func (c *Channel) peer(w http.ResponseWriter, r *http.Request) (tenantID, endpointID, serial string, ok bool) {
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		writeError(w, http.StatusUnauthorized, enrolment.ErrorMTLSRequired)
		return "", "", "", false
	}
	cert := r.TLS.PeerCertificates[0]
	tenantID, endpointID, err := c.CA.Identity(cert, c.now())
	if err != nil {
		writeError(w, http.StatusUnauthorized, enrolment.ErrorCertRejected)
		return "", "", "", false
	}
	return tenantID, endpointID, cert.SerialNumber.Text(16), true
}

// Listen starts HTTPS. Client certificates are requested and checked by the handlers,
// so enrolment can proceed without one.
func Listen(addr string, serverCert tls.Certificate, ca *x509.Certificate) (net.Listener, error) {
	pool := x509.NewCertPool()
	pool.AddCert(ca)
	return tls.Listen("tcp", addr, &tls.Config{
		Certificates: []tls.Certificate{serverCert},
		ClientCAs:    pool,
		ClientAuth:   tls.RequestClientCert,
		MinVersion:   tls.VersionTLS12,
	})
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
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

func writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrTokenUsed):
		writeError(w, http.StatusConflict, enrolment.ErrorTokenUsed)
	case errors.Is(err, store.ErrTokenExpired):
		writeError(w, http.StatusUnauthorized, enrolment.ErrorTokenExpired)
	case errors.Is(err, store.ErrTokenInvalid):
		writeError(w, http.StatusUnauthorized, enrolment.ErrorTokenInvalid)
	case errors.Is(err, store.ErrCertRevoked):
		writeError(w, http.StatusUnauthorized, enrolment.ErrorCertRevoked)
	case errors.Is(err, store.ErrCertExpired):
		writeError(w, http.StatusUnauthorized, enrolment.ErrorCertExpired)
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusUnauthorized, enrolment.ErrorCertRejected)
	case errors.Is(err, store.ErrConflict):
		writeError(w, http.StatusConflict, "conflict")
	case errors.Is(err, store.ErrInvalid):
		writeError(w, http.StatusBadRequest, "invalid")
	default:
		log.Printf("gateway: %v", err)
		writeError(w, http.StatusInternalServerError, "internal")
	}
}

// Compile-time check that the control-plane store is the directory.
var _ Directory = (*store.DB)(nil)
