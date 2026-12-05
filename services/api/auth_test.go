package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAuthRejectsMissingAndMismatchedTenant(t *testing.T) {
	s := NewServer(nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/v1/tenants/11111111-1111-4111-8111-111111111111/endpoints", nil)
	req.SetPathValue("tenantID", "11111111-1111-4111-8111-111111111111")
	rr := httptest.NewRecorder()
	s.listEndpoints(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, body %s", rr.Code, rr.Body)
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/tenants/11111111-1111-4111-8111-111111111111/endpoints", nil)
	req.SetPathValue("tenantID", "11111111-1111-4111-8111-111111111111")
	req.Header.Set("X-Tenant-ID", "22222222-2222-4222-8222-222222222222")
	rr = httptest.NewRecorder()
	s.listEndpoints(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("status = %d, body %s", rr.Code, rr.Body)
	}
}
