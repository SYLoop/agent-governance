package gateway

import (
	"crypto/x509"
	"encoding/pem"
	"testing"
	"time"
)

func TestIssueClientCertIsSignedByCA(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	ca, err := GenerateAuthority(now)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ca.IssueClient("11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", now, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(got.CertPEM)
	if block == nil {
		t.Fatal("cert pem")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	tenant, endpoint, err := ca.Identity(cert, now)
	if err != nil {
		t.Fatal(err)
	}
	if tenant != "11111111-1111-4111-8111-111111111111" || endpoint != "22222222-2222-4222-8222-222222222222" {
		t.Fatalf("identity = %s %s", tenant, endpoint)
	}
	if cert.SerialNumber.Text(16) != got.Serial {
		t.Fatalf("serial = %s, material %s", cert.SerialNumber.Text(16), got.Serial)
	}
	other, err := GenerateAuthority(now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := other.Identity(cert, now); err == nil {
		t.Fatal("foreign CA accepted the client cert")
	}
}

func TestAuthorityPersists(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	first, err := LoadOrCreateAuthority(dir, now)
	if err != nil {
		t.Fatal(err)
	}
	second, err := LoadOrCreateAuthority(dir, now)
	if err != nil {
		t.Fatal(err)
	}
	if first.Fingerprint() != second.Fingerprint() {
		t.Fatalf("fingerprint changed: %s %s", first.Fingerprint(), second.Fingerprint())
	}
}
