package console_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yansigit/agent-governance/contracts/control"
	"github.com/yansigit/agent-governance/contracts/rbac"
	"github.com/yansigit/agent-governance/endpoint/agent/runtime"
	"github.com/yansigit/agent-governance/observability"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func TestTraceSpansConsoleAPIEndpoint(t *testing.T) {
	mem := observability.InstallMemory("e2e")
	t.Cleanup(func() { _ = mem.Shutdown(context.Background()) })

	secret := "sk-" + strings.Repeat("e", 24)
	api := newTracePlane(t)
	world := newWorldAt(t, nil, false, api.URL)
	agent, err := runtime.Start(context.Background(), runtime.Config{
		ControlURL: api.URL,
		TenantID:   tenantA,
		EndpointID: endpointA,
		StateDir:   t.TempDir(),
		ListenAddr: "127.0.0.1:0",
		WaitMS:     40,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = agent.Close() })

	admin := login(t, world.srv.URL, world.emails[rbac.Admin])
	status, body, _ := admin.do(http.MethodPost, "/api/kill-switch", map[string]any{
		"engaged": true, "scope": "tenant", "confirmed": true,
		"reason": "stop " + secret,
	}, nil)
	if status != http.StatusOK {
		t.Fatalf("kill %d %s", status, body)
	}

	deadline := time.Now().Add(5 * time.Second)
	var spans []sdktrace.ReadOnlySpan
	for time.Now().Before(deadline) {
		spans = mem.Spans.Ended()
		if traceHasComponents(spans, "console", "api", "endpoint") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !traceHasComponents(spans, "console", "api", "endpoint") {
		t.Fatalf("no trace spanned console, api, and endpoint (%d spans)", len(spans))
	}
	text := ""
	for _, sp := range spans {
		text += sp.Name() + "\n"
		for _, a := range sp.Attributes() {
			text += string(a.Key) + "=" + a.Value.String() + "\n"
		}
	}
	if strings.Contains(text, secret) || strings.Contains(text, "PROMPT") {
		t.Fatalf("payload leaked into the trace:\n%s", text)
	}
}

func traceHasComponents(spans []sdktrace.ReadOnlySpan, want ...string) bool {
	by := map[string]map[string]struct{}{}
	for _, sp := range spans {
		id := sp.SpanContext().TraceID().String()
		if by[id] == nil {
			by[id] = map[string]struct{}{}
		}
		for _, a := range sp.Attributes() {
			if string(a.Key) == "governance.component" {
				by[id][a.Value.AsString()] = struct{}{}
			}
		}
	}
	for _, set := range by {
		ok := true
		for _, name := range want {
			if _, has := set[name]; !has {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func newTracePlane(t *testing.T) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	var cmds []control.Command
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/tenants/{tenantID}/kills", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Scope   string `json:"scope"`
			ScopeID string `json:"scope_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		cmd := control.Command{
			ID: "kill-e2e", Scope: body.Scope, ScopeID: body.ScopeID,
			IssuedAt: time.Now().UTC(), Created: true,
			TraceParent: observability.TraceParent(r.Context()),
		}
		mu.Lock()
		cmds = []control.Command{cmd}
		mu.Unlock()
		writeTraceJSON(w, http.StatusOK, cmd)
	})
	mux.HandleFunc("GET /v1/tenants/{tenantID}/kills", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		out := append([]control.Command(nil), cmds...)
		mu.Unlock()
		if out == nil {
			out = []control.Command{}
		}
		writeTraceJSON(w, http.StatusOK, out)
	})
	mux.HandleFunc("GET /v1/tenants/{tenantID}/endpoints/{endpointID}/control", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		out := append([]control.Command(nil), cmds...)
		mu.Unlock()
		if out == nil {
			out = []control.Command{}
		}
		writeTraceJSON(w, http.StatusOK, control.View{AsOf: time.Now().UTC(), Commands: out, Blocks: []control.Block{}})
	})
	ack := func(w http.ResponseWriter, _ *http.Request) {
		writeTraceJSON(w, http.StatusOK, map[string]any{"first": true})
	}
	mux.HandleFunc("POST /v1/tenants/{tenantID}/endpoints/{endpointID}/events", ack)
	mux.HandleFunc("POST /v1/tenants/{tenantID}/endpoints/{endpointID}/kill-acks", ack)
	mux.HandleFunc("POST /v1/tenants/{tenantID}/endpoints/{endpointID}/sessions", func(w http.ResponseWriter, r *http.Request) {
		writeTraceJSON(w, http.StatusCreated, control.Session{
			ID: "sess", EndpointID: endpointA, Family: "grok", State: control.StateRunning, StartedAt: time.Now().UTC(),
		})
	})
	srv := httptest.NewServer(observability.Wrap("api", mux))
	t.Cleanup(srv.Close)
	return srv
}

func writeTraceJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
