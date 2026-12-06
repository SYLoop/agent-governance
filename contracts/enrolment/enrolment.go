package enrolment

import "time"

// Error strings returned in {"error":"..."} bodies.
const (
	ErrorTokenInvalid = "token invalid"
	ErrorTokenUsed    = "token used"
	ErrorTokenExpired = "token expired"
	ErrorMTLSRequired = "mtls required"
	ErrorCertRevoked  = "cert revoked"
	ErrorCertExpired  = "cert expired"
	ErrorCertRejected = "cert rejected"
)

// EnrolRequest is the body of POST /v1/enrol. The token is single-use.
type EnrolRequest struct {
	Token           string `json:"token"`
	Hostname        string `json:"hostname"`
	OS              string `json:"os"`
	EndpointVersion string `json:"endpoint_version"`
}

// EnrolResponse is the client certificate material. The private key is
// returned once and is not stored by the control plane.
type EnrolResponse struct {
	EndpointID string    `json:"endpoint_id"`
	TenantID   string    `json:"tenant_id"`
	Serial     string    `json:"serial"`
	CertPEM    string    `json:"cert_pem"`
	KeyPEM     string    `json:"key_pem"`
	CACertPEM  string    `json:"ca_cert_pem"`
	NotAfter   time.Time `json:"not_after"`
}

// HeartbeatResponse is the body of a successful mTLS heartbeat.
type HeartbeatResponse struct {
	OK         bool   `json:"ok"`
	EndpointID string `json:"endpoint_id"`
	TenantID   string `json:"tenant_id"`
}

// TokenResponse is the admin response for a newly minted enrolment token.
// The plaintext is not stored and cannot be fetched again.
type TokenResponse struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}
