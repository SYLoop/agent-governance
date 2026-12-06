//go:build integration

package api_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/yansigit/agent-governance/contracts/enrolment"
	"github.com/yansigit/agent-governance/services/api"
	"github.com/yansigit/agent-governance/services/gateway"
)

func TestEnrolmentHTTPIssuesCertAndRequiresMTLS(t *testing.T) {
	reset(t)
	ctx := context.Background()
	// The TLS client checks the server certificate against the wall clock.
	// The API and the gateway share this instant so token expiry stays fixed.
	now := time.Now().UTC()
	adminHandler := &api.Server{DB: db, Now: func() time.Time { return now }}
	admin := httptest.NewServer(adminHandler.Handler())
	t.Cleanup(admin.Close)

	status, body := doJSON(t, admin.URL+"/v1/tenants", http.MethodPost, "", map[string]any{"name": "Local", "plan": "oss"})
	if status != http.StatusCreated {
		t.Fatalf("tenant %d %s", status, body)
	}
	var tenant struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &tenant); err != nil {
		t.Fatal(err)
	}

	ca, err := gateway.GenerateAuthority(now)
	if err != nil {
		t.Fatal(err)
	}
	pair, err := ca.ServerCertificate(t.TempDir(), []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")}, now)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := gateway.Listen("127.0.0.1:0", pair, ca.Cert)
	if err != nil {
		t.Fatal(err)
	}
	gw := &http.Server{
		Handler:           (&gateway.Channel{CA: ca, DB: db, Now: func() time.Time { return now }, CertTTL: time.Hour}).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() { _ = gw.Serve(ln) }()
	t.Cleanup(func() { _ = gw.Close() })
	base := "https://" + ln.Addr().String()
	pool := x509.NewCertPool()
	pool.AddCert(ca.Cert)

	status, body = doJSON(t, admin.URL+"/v1/tenants/"+tenant.ID+"/enrolment-tokens", http.MethodPost, tenant.ID, map[string]any{"ttl_seconds": 900})
	if status != http.StatusCreated {
		t.Fatalf("token %d %s", status, body)
	}
	var tok enrolment.TokenResponse
	if err := json.Unmarshal(body, &tok); err != nil {
		t.Fatal(err)
	}
	status, body = doJSON(t, admin.URL+"/v1/tenants/"+tenant.ID+"/enrolment-tokens", http.MethodPost, tenant.ID, map[string]any{"ttl_seconds": 10})
	if status != http.StatusBadRequest {
		t.Fatalf("short ttl %d %s", status, body)
	}

	status, body = gwJSON(t, base+"/v1/enrol", pool, nil, enrolment.EnrolRequest{
		Token: tok.Token, Hostname: "devbox", OS: "linux", EndpointVersion: "0.1.0",
	})
	if status != http.StatusCreated {
		t.Fatalf("enrol %d %s", status, body)
	}
	var issued enrolment.EnrolResponse
	if err := json.Unmarshal(body, &issued); err != nil {
		t.Fatal(err)
	}
	cert, err := tls.X509KeyPair([]byte(issued.CertPEM), []byte(issued.KeyPEM))
	if err != nil {
		t.Fatal(err)
	}

	status, body = gwJSON(t, base+"/v1/enrol", pool, nil, enrolment.EnrolRequest{
		Token: tok.Token, Hostname: "second", OS: "linux", EndpointVersion: "0.1.0",
	})
	if status != http.StatusConflict || !bytes.Contains(body, []byte(enrolment.ErrorTokenUsed)) {
		t.Fatalf("reused %d %s", status, body)
	}

	expired, err := db.CreateEnrolmentToken(ctx, tenant.ID, "ada", now.Add(-time.Second), now)
	if err != nil {
		t.Fatal(err)
	}
	status, body = gwJSON(t, base+"/v1/enrol", pool, nil, enrolment.EnrolRequest{
		Token: expired, Hostname: "old", OS: "linux", EndpointVersion: "0.1.0",
	})
	if status != http.StatusUnauthorized || !bytes.Contains(body, []byte(enrolment.ErrorTokenExpired)) {
		t.Fatalf("expired %d %s", status, body)
	}

	status, body = gwJSON(t, base+"/v1/heartbeat", pool, nil, map[string]any{})
	if status != http.StatusUnauthorized || !bytes.Contains(body, []byte(enrolment.ErrorMTLSRequired)) {
		t.Fatalf("no cert %d %s", status, body)
	}
	status, body = gwJSON(t, base+"/v1/heartbeat", pool, &cert, map[string]any{})
	if status != http.StatusOK {
		t.Fatalf("heartbeat %d %s", status, body)
	}

	status, body = doJSON(t, admin.URL+"/v1/tenants/"+tenant.ID+"/certificates/"+issued.Serial+"/revoke", http.MethodPost, tenant.ID, map[string]any{})
	if status != http.StatusOK {
		t.Fatalf("revoke %d %s", status, body)
	}
	status, body = gwJSON(t, base+"/v1/heartbeat", pool, &cert, map[string]any{})
	if status != http.StatusUnauthorized || !bytes.Contains(body, []byte(enrolment.ErrorCertRevoked)) {
		t.Fatalf("revoked %d %s", status, body)
	}

	status, body = doJSON(t, admin.URL+"/v1/tenants/"+tenant.ID+"/enrolment-tokens", http.MethodPost, tenant.ID, map[string]any{"ttl_seconds": 900})
	if status != http.StatusCreated {
		t.Fatalf("second token %d %s", status, body)
	}
	var tok2 enrolment.TokenResponse
	if err := json.Unmarshal(body, &tok2); err != nil {
		t.Fatal(err)
	}
	status, body = gwJSON(t, base+"/v1/enrol", pool, nil, enrolment.EnrolRequest{
		Token: tok2.Token, Hostname: "rotatebox", OS: "linux", EndpointVersion: "0.1.0",
	})
	if status != http.StatusCreated {
		t.Fatalf("second enrol %d %s", status, body)
	}
	var second enrolment.EnrolResponse
	if err := json.Unmarshal(body, &second); err != nil {
		t.Fatal(err)
	}
	secondCert, err := tls.X509KeyPair([]byte(second.CertPEM), []byte(second.KeyPEM))
	if err != nil {
		t.Fatal(err)
	}
	status, body = gwJSON(t, base+"/v1/certificates/rotate", pool, &secondCert, map[string]any{})
	if status != http.StatusOK {
		t.Fatalf("rotate %d %s", status, body)
	}
	var rotated enrolment.EnrolResponse
	if err := json.Unmarshal(body, &rotated); err != nil {
		t.Fatal(err)
	}
	status, _ = gwJSON(t, base+"/v1/heartbeat", pool, &secondCert, map[string]any{})
	if status != http.StatusUnauthorized {
		t.Fatalf("old cert after rotate status %d", status)
	}
	newCert, err := tls.X509KeyPair([]byte(rotated.CertPEM), []byte(rotated.KeyPEM))
	if err != nil {
		t.Fatal(err)
	}
	status, body = gwJSON(t, base+"/v1/heartbeat", pool, &newCert, map[string]any{})
	if status != http.StatusOK {
		t.Fatalf("rotated heartbeat %d %s", status, body)
	}
}

func gwJSON(t *testing.T, url string, pool *x509.CertPool, cert *tls.Certificate, body any) (int, []byte) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	if cert != nil {
		cfg.Certificates = []tls.Certificate{*cert}
	}
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: cfg}}
	res, err := client.Post(url, "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	got, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, got
}

func doJSON(t *testing.T, url, method, tenant string, body any) (int, []byte) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(method, url, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if tenant != "" {
		req.Header.Set("X-Tenant-ID", tenant)
		req.Header.Set("X-Actor", "ada")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	got, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, got
}
