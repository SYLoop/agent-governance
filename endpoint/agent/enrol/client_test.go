package enrol_test

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/yansigit/agent-governance/contracts/enrolment"
	"github.com/yansigit/agent-governance/endpoint/agent/enrol"
)

func TestEnrolRejectsMismatchedCA(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(enrolment.EnrolResponse{
			CACertPEM: "-----BEGIN CERTIFICATE-----\nMAo=\n-----END CERTIFICATE-----\n",
		})
	}))
	t.Cleanup(srv.Close)
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	client := enrol.Client{BaseURL: srv.URL, CACertPEM: caPEM}
	_, err := client.Enrol(context.Background(), "agtok_example", "host", "linux", "0.1.0")
	if err == nil {
		t.Fatal("expected ca mismatch")
	}
}

func TestWriteStateKeepsKeyPrivate(t *testing.T) {
	dir := t.TempDir()
	err := enrol.WriteState(dir, "https://localhost:8443", enrolment.EnrolResponse{
		TenantID: "t", EndpointID: "e", Serial: "ab",
		CertPEM: "cert", KeyPEM: "key", CACertPEM: "ca",
	})
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir + "/key.pem")
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("key mode = %o", info.Mode().Perm())
	}
	st, ca, cert, key, err := enrol.ReadState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.URL != "https://localhost:8443" || st.EndpointID != "e" || string(ca) != "ca" || string(cert) != "cert" || string(key) != "key" {
		t.Fatalf("state = %+v ca=%s", st, ca)
	}
}
