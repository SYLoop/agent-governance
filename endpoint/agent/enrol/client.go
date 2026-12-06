// Package enrol is the endpoint agent's enrolment client.
// A one-time token bootstraps a client certificate. Later calls present that certificate.
package enrol

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/yansigit/agent-governance/contracts/enrolment"
)

// State is the on-disk enrolment result. The key file is mode 0600.
type State struct {
	URL        string `json:"url"`
	TenantID   string `json:"tenant_id"`
	EndpointID string `json:"endpoint_id"`
	Serial     string `json:"serial"`
}

// Client talks to the gateway. CACertPEM is required. CertPEM and KeyPEM
// are required for heartbeat and rotation.
type Client struct {
	BaseURL   string
	CACertPEM []byte
	CertPEM   []byte
	KeyPEM    []byte
}

// Enrol exchanges a one-time token for a client certificate.
func (c *Client) Enrol(ctx context.Context, token, hostname, osName, version string) (enrolment.EnrolResponse, error) {
	var out enrolment.EnrolResponse
	err := c.do(ctx, http.MethodPost, "/v1/enrol", false, enrolment.EnrolRequest{
		Token: token, Hostname: hostname, OS: osName, EndpointVersion: version,
	}, &out)
	if err != nil {
		return enrolment.EnrolResponse{}, err
	}
	if err := sameCA(c.CACertPEM, []byte(out.CACertPEM)); err != nil {
		return enrolment.EnrolResponse{}, err
	}
	return out, nil
}

// Heartbeat proves the client certificate is still accepted.
func (c *Client) Heartbeat(ctx context.Context) (enrolment.HeartbeatResponse, error) {
	var out enrolment.HeartbeatResponse
	err := c.do(ctx, http.MethodPost, "/v1/heartbeat", true, map[string]any{}, &out)
	return out, err
}

// Rotate replaces the client certificate. The previous serial is revoked.
func (c *Client) Rotate(ctx context.Context) (enrolment.EnrolResponse, error) {
	var out enrolment.EnrolResponse
	err := c.do(ctx, http.MethodPost, "/v1/certificates/rotate", true, map[string]any{}, &out)
	if err != nil {
		return enrolment.EnrolResponse{}, err
	}
	if err := sameCA(c.CACertPEM, []byte(out.CACertPEM)); err != nil {
		return enrolment.EnrolResponse{}, err
	}
	return out, nil
}

func (c *Client) do(ctx context.Context, method, path string, clientCert bool, body, dst any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	transport, err := c.transport(clientCert)
	if err != nil {
		return err
	}
	httpClient := &http.Client{Timeout: 30 * time.Second, Transport: transport}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	respBody, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		var env struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(respBody, &env)
		if env.Error == "" {
			env.Error = res.Status
		}
		return &StatusError{Code: res.StatusCode, ErrorString: env.Error}
	}
	if dst == nil {
		return nil
	}
	return json.Unmarshal(respBody, dst)
}

// StatusError is a non-2xx gateway response.
type StatusError struct {
	Code        int
	ErrorString string
}

func (e *StatusError) Error() string { return e.ErrorString }

func (c *Client) transport(clientCert bool) (*http.Transport, error) {
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(c.CACertPEM) {
		return nil, errors.New("ca cert")
	}
	cfg := &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	if clientCert {
		pair, err := tls.X509KeyPair(c.CertPEM, c.KeyPEM)
		if err != nil {
			return nil, err
		}
		cfg.Certificates = []tls.Certificate{pair}
	}
	return &http.Transport{TLSClientConfig: cfg}, nil
}

func sameCA(pinned, returned []byte) error {
	if len(returned) == 0 {
		return errors.New("response missing ca")
	}
	if fingerprint(pinned) != fingerprint(returned) {
		return errors.New("ca fingerprint mismatch")
	}
	return nil
}

func fingerprint(pemBytes []byte) string {
	block, _ := pem.Decode(pemBytes)
	if block == nil || block.Type != "CERTIFICATE" {
		return ""
	}
	sum := sha256.Sum256(block.Bytes)
	return hex.EncodeToString(sum[:])
}
