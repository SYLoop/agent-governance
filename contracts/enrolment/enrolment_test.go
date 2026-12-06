package enrolment

import (
	"encoding/json"
	"testing"
	"time"
)

func TestEnrolJSONFields(t *testing.T) {
	raw, err := json.Marshal(EnrolRequest{
		Token: "agtok_x", Hostname: "mbp", OS: "linux", EndpointVersion: "0.1.0",
	})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"token", "hostname", "os", "endpoint_version"} {
		if _, ok := m[key]; !ok {
			t.Errorf("missing %s", key)
		}
	}
	res, err := json.Marshal(EnrolResponse{NotAfter: time.Unix(0, 0).UTC(), EndpointID: "e", TenantID: "t", Serial: "ab"})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(res, &m); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"endpoint_id", "tenant_id", "serial", "cert_pem", "key_pem", "ca_cert_pem", "not_after"} {
		if _, ok := m[key]; !ok {
			t.Errorf("response missing %s", key)
		}
	}
}
