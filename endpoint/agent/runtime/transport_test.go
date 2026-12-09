package runtime

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type bearerRT struct{}

func (bearerRT) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer m2m")
	return http.DefaultTransport.RoundTrip(r)
}

// With an authenticating Transport the agent sends the bearer token and
// none of the legacy tenant headers.
func TestTransportReplacesLegacyHeaders(t *testing.T) {
	seen := make(chan http.Header, 16)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case seen <- r.Header.Clone():
		default:
		}
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	t.Cleanup(srv.Close)
	a, err := Start(t.Context(), Config{ControlURL: srv.URL, TenantID: "t1", EndpointID: "e1", StateDir: t.TempDir(), WaitMS: 50, Transport: bearerRT{}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	select {
	case h := <-seen:
		if h.Get("Authorization") != "Bearer m2m" || h.Get("X-Tenant-ID") != "" || h.Get("X-Actor") != "" {
			t.Fatalf("headers: auth=%q tenant=%q actor=%q", h.Get("Authorization"), h.Get("X-Tenant-ID"), h.Get("X-Actor"))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("agent made no call")
	}
}
