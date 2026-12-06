package gateway

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/yansigit/agent-governance/contracts/enrolment"
	"github.com/yansigit/agent-governance/contracts/registry"
	"github.com/yansigit/agent-governance/services/store"
)

func TestEnrolmentRequiresMTLSAfterToken(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	clock := now
	ca, err := GenerateAuthority(now)
	if err != nil {
		t.Fatal(err)
	}
	dir := &memDir{tokens: map[string]*memToken{}, certs: map[string]*memCert{}}
	const tenant = "11111111-1111-4111-8111-111111111111"
	valid := dir.addToken(tenant, now.Add(15*time.Minute))
	expired := dir.addToken(tenant, now.Add(-time.Second))

	pair, err := ca.ServerCertificate(t.TempDir(), []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")}, now)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := Listen("127.0.0.1:0", pair, ca.Cert)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{
		Handler:           (&Channel{CA: ca, DB: dir, Now: func() time.Time { return clock }, CertTTL: time.Hour}).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	pool := x509.NewCertPool()
	pool.AddCert(ca.Cert)
	base := "https://" + ln.Addr().String()

	status, body := postJSON(t, base+"/v1/enrol", pool, nil, enrolment.EnrolRequest{
		Token: valid, Hostname: "devbox", OS: "linux", EndpointVersion: "0.1.0",
	})
	if status != http.StatusCreated {
		t.Fatalf("enrol status = %d %s", status, body)
	}
	var issued enrolment.EnrolResponse
	if err := json.Unmarshal(body, &issued); err != nil {
		t.Fatal(err)
	}
	if issued.CertPEM == "" || issued.KeyPEM == "" || issued.EndpointID == "" || issued.Serial == "" {
		t.Fatalf("incomplete enrolment response: %+v", issued)
	}
	cert, err := tls.X509KeyPair([]byte(issued.CertPEM), []byte(issued.KeyPEM))
	if err != nil {
		t.Fatal(err)
	}
	leaf := leafOf(t, issued.CertPEM)
	gotTenant, gotEndpoint, err := ca.Identity(leaf, now)
	if err != nil {
		t.Fatal(err)
	}
	if gotTenant != tenant || gotEndpoint != issued.EndpointID || leaf.SerialNumber.Text(16) != issued.Serial {
		t.Fatalf("cert identity tenant=%s endpoint=%s serial=%s", gotTenant, gotEndpoint, leaf.SerialNumber.Text(16))
	}

	status, body = postJSON(t, base+"/v1/enrol", pool, nil, enrolment.EnrolRequest{
		Token: valid, Hostname: "other", OS: "linux", EndpointVersion: "0.1.0",
	})
	if status != http.StatusConflict || !bytes.Contains(body, []byte(enrolment.ErrorTokenUsed)) {
		t.Fatalf("reused token status = %d %s", status, body)
	}

	status, body = postJSON(t, base+"/v1/enrol", pool, nil, enrolment.EnrolRequest{
		Token: expired, Hostname: "old", OS: "linux", EndpointVersion: "0.1.0",
	})
	if status != http.StatusUnauthorized || !bytes.Contains(body, []byte(enrolment.ErrorTokenExpired)) {
		t.Fatalf("expired token status = %d %s", status, body)
	}

	status, body = postJSON(t, base+"/v1/heartbeat", pool, nil, map[string]any{})
	if status != http.StatusUnauthorized || !bytes.Contains(body, []byte(enrolment.ErrorMTLSRequired)) {
		t.Fatalf("heartbeat without cert status = %d %s", status, body)
	}

	status, body = postJSON(t, base+"/v1/heartbeat", pool, &cert, map[string]any{})
	if status != http.StatusOK || !bytes.Contains(body, []byte(`"ok":true`)) {
		t.Fatalf("heartbeat status = %d %s", status, body)
	}

	if err := dir.RevokeCert(context.Background(), tenant, "admin", issued.Serial, now); err != nil {
		t.Fatal(err)
	}
	status, body = postJSON(t, base+"/v1/heartbeat", pool, &cert, map[string]any{})
	if status != http.StatusUnauthorized || !bytes.Contains(body, []byte(enrolment.ErrorCertRevoked)) {
		t.Fatalf("revoked heartbeat status = %d %s", status, body)
	}

	rotatedToken := dir.addToken(tenant, now.Add(time.Hour))
	status, body = postJSON(t, base+"/v1/enrol", pool, nil, enrolment.EnrolRequest{
		Token: rotatedToken, Hostname: "rotate-me", OS: "linux", EndpointVersion: "0.1.0",
	})
	if status != http.StatusCreated {
		t.Fatalf("second enrol status = %d %s", status, body)
	}
	var second enrolment.EnrolResponse
	if err := json.Unmarshal(body, &second); err != nil {
		t.Fatal(err)
	}
	secondCert, err := tls.X509KeyPair([]byte(second.CertPEM), []byte(second.KeyPEM))
	if err != nil {
		t.Fatal(err)
	}
	status, body = postJSON(t, base+"/v1/certificates/rotate", pool, &secondCert, map[string]any{})
	if status != http.StatusOK {
		t.Fatalf("rotate status = %d %s", status, body)
	}
	var rotated enrolment.EnrolResponse
	if err := json.Unmarshal(body, &rotated); err != nil {
		t.Fatal(err)
	}
	if rotated.Serial == second.Serial || rotated.KeyPEM == "" {
		t.Fatalf("rotation did not replace the cert: %+v", rotated)
	}
	status, _ = postJSON(t, base+"/v1/heartbeat", pool, &secondCert, map[string]any{})
	if status != http.StatusUnauthorized {
		t.Fatalf("old cert after rotate status = %d", status)
	}
	newCert, err := tls.X509KeyPair([]byte(rotated.CertPEM), []byte(rotated.KeyPEM))
	if err != nil {
		t.Fatal(err)
	}
	status, body = postJSON(t, base+"/v1/heartbeat", pool, &newCert, map[string]any{})
	if status != http.StatusOK {
		t.Fatalf("new cert heartbeat status = %d %s", status, body)
	}
}

func postJSON(t *testing.T, url string, pool *x509.CertPool, cert *tls.Certificate, body any) (int, []byte) {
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

func leafOf(t *testing.T, certPEM string) *x509.Certificate {
	t.Helper()
	block, _ := pem.Decode([]byte(certPEM))
	if block == nil {
		t.Fatal("pem")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

type memToken struct {
	tenant  string
	expires time.Time
	used    bool
}

type memCert struct {
	tenant, endpoint string
	notBefore        time.Time
	notAfter         time.Time
	revoked          bool
}

type memDir struct {
	mu     sync.Mutex
	seq    int
	tokens map[string]*memToken
	certs  map[string]*memCert
}

func (m *memDir) addToken(tenant string, expires time.Time) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		panic(err)
	}
	plain := "agtok_" + base64.RawURLEncoding.EncodeToString(raw)
	m.tokens[string(store.TokenHash(plain))] = &memToken{tenant: tenant, expires: expires}
	return plain
}

func (m *memDir) nextEndpoint() string {
	m.seq++
	return fmt.Sprintf("33333333-3333-4333-8333-%012d", m.seq)
}

func (m *memDir) EnrolWithToken(ctx context.Context, token string, in registry.NewEndpoint, now time.Time, issue func(tenantID, endpointID string) (store.IssuedCert, error)) (registry.Endpoint, store.IssuedCert, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	tok := m.tokens[string(store.TokenHash(token))]
	if tok == nil || len(token) < 6 {
		return registry.Endpoint{}, store.IssuedCert{}, store.ErrTokenInvalid
	}
	if tok.used {
		return registry.Endpoint{}, store.IssuedCert{}, store.ErrTokenUsed
	}
	if !tok.expires.After(now) {
		return registry.Endpoint{}, store.IssuedCert{}, store.ErrTokenExpired
	}
	endpointID := m.nextEndpoint()
	issued, err := issue(tok.tenant, endpointID)
	if err != nil {
		return registry.Endpoint{}, store.IssuedCert{}, err
	}
	tok.used = true
	m.certs[issued.Serial] = &memCert{
		tenant: tok.tenant, endpoint: endpointID, notBefore: issued.NotBefore, notAfter: issued.NotAfter,
	}
	return registry.Endpoint{
		ID: endpointID, TenantID: tok.tenant, Hostname: in.Hostname, OS: in.OS, EndpointVersion: in.EndpointVersion,
		EnrolledAt: now, LastSeenAt: now,
	}, issued, nil
}

func (m *memDir) ActiveCert(ctx context.Context, tenantID, endpointID, serial string, now time.Time) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cert := m.certs[serial]
	if cert == nil || cert.tenant != tenantID || cert.endpoint != endpointID {
		return "", store.ErrNotFound
	}
	if cert.revoked {
		return "", store.ErrCertRevoked
	}
	if now.Before(cert.notBefore) || !now.Before(cert.notAfter) {
		return "", store.ErrCertExpired
	}
	return cert.endpoint, nil
}

func (m *memDir) RevokeCert(ctx context.Context, tenantID, actor, serial string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cert := m.certs[serial]
	if cert == nil || cert.tenant != tenantID {
		return store.ErrNotFound
	}
	cert.revoked = true
	return nil
}

func (m *memDir) RotateCert(ctx context.Context, tenantID, actor, endpointID, oldSerial string, now time.Time, issue func() (store.IssuedCert, error)) (store.IssuedCert, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	old := m.certs[oldSerial]
	if old == nil || old.tenant != tenantID || old.endpoint != endpointID {
		return store.IssuedCert{}, store.ErrNotFound
	}
	if old.revoked {
		return store.IssuedCert{}, store.ErrCertRevoked
	}
	issued, err := issue()
	if err != nil {
		return store.IssuedCert{}, err
	}
	old.revoked = true
	m.certs[issued.Serial] = &memCert{
		tenant: tenantID, endpoint: endpointID, notBefore: issued.NotBefore, notAfter: issued.NotAfter,
	}
	return issued, nil
}

func (m *memDir) TouchEndpoint(ctx context.Context, tenantID, endpointID string, at time.Time) error {
	return nil
}
