package metrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPushAndAckMoveGaugeAndHistogram(t *testing.T) {
	m := New()
	m.PushOK(3)
	if m.Pending() != 3 {
		t.Fatalf("pending = %v", m.Pending())
	}
	m.Ack(0.012)
	m.Ack(0.004)
	if m.Pending() != 1 {
		t.Fatalf("pending after ack = %v", m.Pending())
	}
	if m.PropagationSamples() != 2 {
		t.Fatalf("samples = %d", m.PropagationSamples())
	}
	m.PushError()
	rr := httptest.NewRecorder()
	m.Handler().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := rr.Body.String()
	for _, want := range []string{
		"governance_policy_push_total",
		"governance_policy_push_propagation_seconds",
		"governance_policy_push_pending",
		`result="ok"`,
		`result="error"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics missing %q", want)
		}
	}
}

func TestPushOKIgnoresZero(t *testing.T) {
	m := New()
	m.PushOK(0)
	if m.Pending() != 0 {
		t.Fatalf("pending = %v", m.Pending())
	}
}
