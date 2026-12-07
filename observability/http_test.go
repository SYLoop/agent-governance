package observability

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func TestHTTPSpanOmitsBodyHeadersAndQuery(t *testing.T) {
	mem := InstallMemory("http")
	t.Cleanup(func() { _ = mem.Shutdown(context.Background()) })

	secret := "sk-" + strings.Repeat("e", 24)
	prompt := "PROMPT-BODY-DO-NOT-EXPORT"
	var sawAuth string
	handler := Wrap("api", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization")
		_, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusNoContent)
	}))
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	body := strings.NewReader(`{"prompt":"` + prompt + `","api_key":"` + secret + `"}`)
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/v1/tenants/t/policies/evaluate?access_token="+secret, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+secret)
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("status %d", res.StatusCode)
	}
	if !strings.Contains(sawAuth, secret) {
		t.Fatal("handler did not see the header the span must hide")
	}
	text := spanText(mem.Spans.Ended())
	for _, hidden := range []string{secret, prompt, "Bearer", "access_token", "authorization"} {
		if strings.Contains(strings.ToLower(text), strings.ToLower(hidden)) {
			t.Fatalf("span contains %q\n%s", hidden, text)
		}
	}
	if !strings.Contains(text, "POST /v1/tenants/t/policies/evaluate") {
		t.Fatalf("path missing:\n%s", text)
	}
	if !strings.Contains(text, "http.response.status_code=204") {
		t.Fatalf("status missing:\n%s", text)
	}
}

func TestClientInjectsTraceParent(t *testing.T) {
	mem := InstallMemory("client")
	t.Cleanup(func() { _ = mem.Shutdown(context.Background()) })

	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("traceparent")
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	ctx, span := Start(context.Background(), "console POST /api/kill-switch")
	defer span.End()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/v1/kills", strings.NewReader(`{"scope":"tenant"}`))
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: Transport("console", nil)}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	parent := TraceParent(ctx)
	if got == "" || !strings.HasPrefix(got, "00-") {
		t.Fatalf("traceparent %q", got)
	}
	if traceID(got) != traceID(parent) {
		t.Fatalf("client trace %s, parent %s", got, parent)
	}
	if !hasComponent(mem.Spans.Ended(), "console") {
		t.Fatal("console client span missing")
	}
}

func traceID(traceparent string) string {
	parts := strings.Split(traceparent, "-")
	if len(parts) < 4 {
		return ""
	}
	return parts[1]
}

func hasComponent(spans []sdktrace.ReadOnlySpan, component string) bool {
	for _, sp := range spans {
		for _, a := range sp.Attributes() {
			if string(a.Key) == "governance.component" && a.Value.AsString() == component {
				return true
			}
		}
	}
	return false
}
