package gateway

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Authority is the control-plane CA that signs the gateway server certificate
// and endpoint client certificates.
type Authority struct {
	Cert *x509.Certificate
	Key  *ecdsa.PrivateKey
	PEM  []byte
}

// ClientMaterial is a signed endpoint certificate and its private key.
type ClientMaterial struct {
	Serial              string
	NotBefore, NotAfter time.Time
	CertPEM, KeyPEM     []byte
}

// LoadOrCreateAuthority reads the CA from dir, or generates one and writes
// ca.crt (0644) and ca.key (0600).
func LoadOrCreateAuthority(dir string, now time.Time) (*Authority, error) {
	certPath := filepath.Join(dir, "ca.crt")
	keyPath := filepath.Join(dir, "ca.key")
	certPEM, certErr := os.ReadFile(certPath)
	keyPEM, keyErr := os.ReadFile(keyPath)
	if certErr == nil && keyErr == nil {
		return ParseAuthority(certPEM, keyPEM)
	}
	if certErr != nil && !errors.Is(certErr, os.ErrNotExist) {
		return nil, certErr
	}
	if keyErr != nil && !errors.Is(keyErr, os.ErrNotExist) {
		return nil, keyErr
	}
	auth, err := GenerateAuthority(now)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	keyDER, err := x509.MarshalECPrivateKey(auth.Key)
	if err != nil {
		return nil, err
	}
	if err := writePEM(keyPath, "EC PRIVATE KEY", keyDER, 0o600); err != nil {
		return nil, err
	}
	if err := os.WriteFile(certPath, auth.PEM, 0o644); err != nil {
		return nil, err
	}
	return auth, nil
}

// GenerateAuthority creates a new ECDSA P-256 CA valid for ten years.
func GenerateAuthority(now time.Time) (*Authority, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := newSerial()
	if err != nil {
		return nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "Agent Governance Control Plane CA", Organization: []string{"Agent Governance"}},
		NotBefore:             now.Add(-time.Hour).UTC(),
		NotAfter:              now.AddDate(10, 0, 0).UTC(),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	return &Authority{Cert: cert, Key: key, PEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})}, nil
}

// ParseAuthority loads a CA certificate and its EC private key.
func ParseAuthority(certPEM, keyPEM []byte) (*Authority, error) {
	block, _ := pem.Decode(certPEM)
	if block == nil {
		return nil, errors.New("ca cert pem")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, err
	}
	keyBlock, _ := pem.Decode(keyPEM)
	if keyBlock == nil {
		return nil, errors.New("ca key pem")
	}
	key, err := x509.ParseECPrivateKey(keyBlock.Bytes)
	if err != nil {
		return nil, err
	}
	return &Authority{Cert: cert, Key: key, PEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})}, nil
}

// Fingerprint is the SHA-256 hex of the CA certificate DER.
func (a *Authority) Fingerprint() string {
	sum := sha256.Sum256(a.Cert.Raw)
	return hex.EncodeToString(sum[:])
}

// ServerCertificate returns the gateway TLS certificate, creating server.crt
// and server.key in dir when they are missing.
func (a *Authority) ServerCertificate(dir string, dnsNames []string, ips []net.IP, now time.Time) (tls.Certificate, error) {
	certPath := filepath.Join(dir, "server.crt")
	keyPath := filepath.Join(dir, "server.key")
	if pair, err := tls.LoadX509KeyPair(certPath, keyPath); err == nil {
		return pair, nil
	}
	serial, err := newSerial()
	if err != nil {
		return tls.Certificate{}, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "agent-governance-gateway"},
		NotBefore:    now.Add(-time.Hour).UTC(),
		NotAfter:     now.AddDate(2, 0, 0).UTC(),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     dnsNames,
		IPAddresses:  ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, a.Cert, &key.PublicKey, a.Key)
	if err != nil {
		return tls.Certificate{}, err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return tls.Certificate{}, err
	}
	if err := writePEM(certPath, "CERTIFICATE", der, 0o644); err != nil {
		return tls.Certificate{}, err
	}
	if err := writePEM(keyPath, "EC PRIVATE KEY", keyDER, 0o600); err != nil {
		return tls.Certificate{}, err
	}
	return tls.LoadX509KeyPair(certPath, keyPath)
}

// IssueClient signs an endpoint client certificate. The URI SAN carries the
// tenant and endpoint ids. The private key is returned to the caller only.
func (a *Authority) IssueClient(tenantID, endpointID string, now time.Time, ttl time.Duration) (ClientMaterial, error) {
	if ttl <= 0 {
		return ClientMaterial{}, errors.New("cert ttl")
	}
	serial, err := newSerial()
	if err != nil {
		return ClientMaterial{}, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return ClientMaterial{}, err
	}
	notBefore := now.Add(-time.Minute).UTC()
	notAfter := now.Add(ttl).UTC()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: endpointID},
		NotBefore:    notBefore,
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		URIs:         []*url.URL{mustURI(tenantID, endpointID)},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, a.Cert, &key.PublicKey, a.Key)
	if err != nil {
		return ClientMaterial{}, err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return ClientMaterial{}, err
	}
	return ClientMaterial{
		Serial:    serial.Text(16),
		NotBefore: notBefore,
		NotAfter:  notAfter,
		CertPEM:   pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		KeyPEM:    pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}),
	}, nil
}

// Identity checks that cert was signed by this CA for client auth and returns
// the tenant and endpoint ids from its URI SAN.
func (a *Authority) Identity(cert *x509.Certificate, now time.Time) (tenantID, endpointID string, err error) {
	pool := x509.NewCertPool()
	pool.AddCert(a.Cert)
	if _, err := cert.Verify(x509.VerifyOptions{
		Roots:       pool,
		CurrentTime: now,
		KeyUsages:   []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}); err != nil {
		return "", "", err
	}
	return parseEndpointURI(cert)
}

func newSerial() (*big.Int, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return nil, err
	}
	buf[0] |= 0x01
	buf[0] &= 0x7f
	return new(big.Int).SetBytes(buf), nil
}

func writePEM(path, typ string, der []byte, mode os.FileMode) error {
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: der}), mode); err != nil {
		return err
	}
	return os.Chmod(path, mode)
}

func endpointURI(tenantID, endpointID string) string {
	return "urn:agent-governance:tenant:" + tenantID + ":endpoint:" + endpointID
}

func mustURI(tenantID, endpointID string) *url.URL {
	u, err := url.Parse(endpointURI(tenantID, endpointID))
	if err != nil {
		panic(err)
	}
	return u
}

func parseEndpointURI(cert *x509.Certificate) (string, string, error) {
	const prefix = "urn:agent-governance:tenant:"
	for _, u := range cert.URIs {
		s := u.String()
		rest, ok := strings.CutPrefix(s, prefix)
		if !ok {
			continue
		}
		tenant, endpoint, ok := strings.Cut(rest, ":endpoint:")
		if !ok || tenant == "" || endpoint == "" {
			continue
		}
		return tenant, endpoint, nil
	}
	return "", "", fmt.Errorf("endpoint uri")
}
