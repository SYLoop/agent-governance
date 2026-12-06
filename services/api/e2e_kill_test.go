//go:build integration

package api_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yansigit/agent-governance/contracts/control"
)

const latencyN = 50

func TestE2EKillPropagationLatencyAndAgentctl(t *testing.T) {
	reset(t)
	cpBin, agentBin, ctlBin := buildBins(t)
	addr := freeAddr(t)
	cpURL := "http://" + addr
	startProc(t, cpBin, nil, []string{
		"GOVERNANCE_ADMIN_DATABASE_URL=" + adminDSN,
		"GOVERNANCE_APP_DATABASE_URL=" + appDSN,
		"GOVERNANCE_APP_ROLE=governance_app",
		"GOVERNANCE_HTTP_ADDR=" + addr,
	}, "control-plane")
	waitReady(t, cpURL)

	tenant, ep := enrollLive(t, cpURL)
	stateDir := t.TempDir()
	agentURL := startAgent(t, agentBin, cpURL, tenant, ep, stateDir, "endpoint-agent")

	// One warmup so the long-poll is connected before the measured runs.
	warm := openLocal(t, agentURL, "claude-code")
	killAndWait(t, cpURL, agentURL, tenant, warm.ID)
	samples := make([]time.Duration, 0, latencyN)
	for i := 0; i < latencyN; i++ {
		sess := openLocal(t, agentURL, "claude-code")
		samples = append(samples, killAndWait(t, cpURL, agentURL, tenant, sess.ID))
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	p50 := durationPercentile(samples, 50)
	p95 := durationPercentile(samples, 95)
	maxd := samples[len(samples)-1]
	fmt.Printf("KILL_LATENCY n=%d p50_ms=%.3f p95_ms=%.3f max_ms=%.3f\n",
		len(samples), ms(p50), ms(p95), ms(maxd))
	t.Logf("KILL_LATENCY n=%d p50_ms=%.3f p95_ms=%.3f max_ms=%.3f", len(samples), ms(p50), ms(p95), ms(maxd))
	if p95 > 2*time.Second {
		t.Fatalf("p95 %s exceeds 2s", p95)
	}

	openLocal(t, agentURL, "codex")
	openLocal(t, agentURL, "opencode")
	end := engageLive(t, cpURL, tenant, control.ScopeEndpoint, ep, "stop machine")
	waitLocal(t, agentURL, func(st liveStatus) bool { return st.BlockedEndpoint && !liveRunning(st) })
	if code, _ := postJSON(t, agentURL+"/v1/sessions", map[string]string{"family": "agy"}, nil); code != http.StatusConflict {
		t.Fatalf("new session after endpoint kill: %d", code)
	}
	releaseLive(t, cpURL, tenant, end.ID)
	waitLocal(t, agentURL, func(st liveStatus) bool { return !st.BlockedEndpoint })
	openLocal(t, agentURL, "agy")

	cmd := exec.Command(ctlBin, "stop", "--addr", agentURL)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("agentctl: %v %s", err, out)
	}
	waitLocal(t, agentURL, func(st liveStatus) bool { return st.BlockedEndpoint && !liveRunning(st) })
	waitAudit(t, cpURL, tenant, "agentctl stop")
	for _, cmd := range listKillsLive(t, cpURL, tenant) {
		if cmd.Reason == "agentctl stop" && cmd.ReleasedAt == nil {
			releaseLive(t, cpURL, tenant, cmd.ID)
		}
	}
	waitLocal(t, agentURL, func(st liveStatus) bool { return !st.BlockedEndpoint })
	openLocal(t, agentURL, "grok")
}

func TestE2EOfflineBufferRedactionAndDelayedKill(t *testing.T) {
	reset(t)
	_, agentBin, _ := buildBins(t)
	addr := freeAddr(t)
	cpURL := "http://" + addr
	startProc(t, buildBinsMustCP(t), nil, []string{
		"GOVERNANCE_ADMIN_DATABASE_URL=" + adminDSN,
		"GOVERNANCE_APP_DATABASE_URL=" + appDSN,
		"GOVERNANCE_APP_ROLE=governance_app",
		"GOVERNANCE_HTTP_ADDR=" + addr,
	}, "control-plane")
	waitReady(t, cpURL)
	tenant, ep := enrollLive(t, cpURL)
	gate := newGate(t, cpURL)
	stateDir := t.TempDir()
	agentURL := startAgent(t, agentBin, gate.url, tenant, ep, stateDir, "endpoint-agent")

	secret := "AKIA" + "IOSFODNN7EXAMPLE"
	sess := openLocal(t, agentURL, "claude-code")
	code, raw := postJSON(t, agentURL+"/v1/events", map[string]any{
		"kind": control.EventToolCall,
		"payload": map[string]any{
			"args":     "token count is 4096 key " + secret,
			"note":     "the password policy requires 12 characters",
			"password": "hunter2secret",
		},
	}, nil)
	if code != http.StatusAccepted {
		t.Fatalf("event %d %s", code, raw)
	}
	waitUntil(t, 3*time.Second, func() bool {
		text := strings.Join(listEventText(t, cpURL, tenant, ep), "\n")
		return strings.Contains(text, "token count is 4096") && !strings.Contains(text, secret)
	})
	gate.mu.Lock()
	wire := strings.Join(gate.bodies, "\n")
	gate.mu.Unlock()
	if strings.Contains(wire, secret) || strings.Contains(wire, "hunter2secret") {
		t.Fatalf("secret crossed the proxy: %s", wire)
	}
	if !strings.Contains(wire, "token count is 4096") || !strings.Contains(wire, "password policy") {
		t.Fatalf("benign text missing on the wire: %s", wire)
	}

	gate.down()
	marker := "offline-benign-marker"
	code, raw = postJSON(t, agentURL+"/v1/events", map[string]any{
		"kind":    control.EventToolCall,
		"payload": map[string]any{"args": marker + " " + secret},
	}, nil)
	if code != http.StatusAccepted {
		t.Fatalf("offline event %d %s", code, raw)
	}
	disk, err := os.ReadFile(filepath.Join(stateDir, "outbox.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(disk), secret) || !strings.Contains(string(disk), marker) {
		t.Fatalf("disk copy = %s", disk)
	}
	time.Sleep(150 * time.Millisecond)
	if text := strings.Join(listEventText(t, cpURL, tenant, ep), "\n"); strings.Contains(text, marker) {
		t.Fatal("offline event reached the control plane")
	}
	if st := getLocal(t, agentURL); !liveRunningID(st, sess.ID) {
		t.Fatalf("session ended before the kill: %+v", st)
	}
	engageLive(t, cpURL, tenant, control.ScopeEndpoint, ep, "while disconnected")
	time.Sleep(200 * time.Millisecond)
	if st := getLocal(t, agentURL); !liveRunningID(st, sess.ID) {
		t.Fatalf("disconnected endpoint applied the kill: %+v", st)
	}
	gate.up()
	waitLocal(t, agentURL, func(st liveStatus) bool {
		return st.BlockedEndpoint && !liveRunningID(st, sess.ID)
	})
	waitUntil(t, 3*time.Second, func() bool {
		text := strings.Join(listEventText(t, cpURL, tenant, ep), "\n")
		return strings.Contains(text, marker) && !strings.Contains(text, secret)
	})
}

func ms(d time.Duration) float64 {
	return float64(d) / float64(time.Millisecond)
}

func durationPercentile(sorted []time.Duration, p float64) time.Duration {
	rank := int(math.Ceil(p / 100 * float64(len(sorted))))
	if rank < 1 {
		rank = 1
	}
	if rank > len(sorted) {
		rank = len(sorted)
	}
	return sorted[rank-1]
}

func killAndWait(t *testing.T, cpURL, agentURL, tenant, sessionID string) time.Duration {
	t.Helper()
	start := time.Now()
	engageLive(t, cpURL, tenant, control.ScopeSession, sessionID, "latency")
	waitLocal(t, agentURL, func(st liveStatus) bool {
		for _, s := range st.Sessions {
			if s.ID == sessionID {
				return s.State == control.StateKilled
			}
		}
		return false
	})
	return time.Since(start)
}

type liveSession struct {
	ID    string `json:"id"`
	State string `json:"state"`
}

type liveStatus struct {
	BlockedTenant   bool          `json:"blocked_tenant"`
	BlockedEndpoint bool          `json:"blocked_endpoint"`
	Buffered        int           `json:"buffered"`
	Sessions        []liveSession `json:"sessions"`
}

func liveRunning(st liveStatus) bool {
	for _, s := range st.Sessions {
		if s.State == control.StateRunning {
			return true
		}
	}
	return false
}

func liveRunningID(st liveStatus, id string) bool {
	for _, s := range st.Sessions {
		if s.ID == id && s.State == control.StateRunning {
			return true
		}
	}
	return false
}

func moduleRoot() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		panic("caller")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "../.."))
}

var (
	binOnce      sync.Once
	cpBinPath    string
	agentBinPath string
	agentctlPath string
	binBuildErr  error
)

func buildBins(t *testing.T) (string, string, string) {
	t.Helper()
	binOnce.Do(func() {
		dir, err := os.MkdirTemp("", "wp05-kill-bins-")
		if err != nil {
			binBuildErr = err
			return
		}
		root := moduleRoot()
		cpBinPath = filepath.Join(dir, "controlplane")
		agentBinPath = filepath.Join(dir, "endpoint-agent")
		agentctlPath = filepath.Join(dir, "agentctl")
		if err := goBuild(filepath.Join(root, "services/api"), cpBinPath, "./cmd/controlplane"); err != nil {
			binBuildErr = err
			return
		}
		if err := goBuild(filepath.Join(root, "endpoint/agent"), agentBinPath, "./cmd/agent"); err != nil {
			binBuildErr = err
			return
		}
		if err := goBuild(filepath.Join(root, "endpoint/agent"), agentctlPath, "./cmd/agentctl"); err != nil {
			binBuildErr = err
		}
	})
	if binBuildErr != nil {
		t.Fatal(binBuildErr)
	}
	return cpBinPath, agentBinPath, agentctlPath
}

func buildBinsMustCP(t *testing.T) string {
	t.Helper()
	cp, _, _ := buildBins(t)
	return cp
}

func goBuild(dir, out, pkg string) error {
	cmd := exec.Command("go", "build", "-o", out, pkg)
	cmd.Dir = dir
	raw, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("build %s: %w\n%s", pkg, err, raw)
	}
	return nil
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func startProc(t *testing.T, bin string, args []string, env []string, name string) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Env = append(os.Environ(), env...)
	logPath := filepath.Join(t.TempDir(), name+".log")
	f, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdout = f
	cmd.Stderr = f
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		_ = f.Close()
		if t.Failed() {
			b, _ := os.ReadFile(logPath)
			t.Logf("%s log:\n%s", name, b)
		}
	})
}

func startAgent(t *testing.T, bin, controlURL, tenant, endpoint, stateDir, actor string) string {
	t.Helper()
	addrFile := filepath.Join(t.TempDir(), "agent.addr")
	startProc(t, bin, []string{
		"-control-url", controlURL,
		"-tenant", tenant,
		"-endpoint", endpoint,
		"-actor", actor,
		"-state-dir", stateDir,
		"-addr-file", addrFile,
		"-wait-ms", "2000",
	}, nil, "endpoint-agent")
	var addr string
	waitUntil(t, 5*time.Second, func() bool {
		b, err := os.ReadFile(addrFile)
		if err != nil {
			return false
		}
		addr = strings.TrimSpace(string(b))
		return strings.HasPrefix(addr, "http://")
	})
	waitUntil(t, 5*time.Second, func() bool {
		code, _, err := httpStatus(t, addr+"/v1/status")
		return err == nil && code == http.StatusOK
	})
	return addr
}

func waitReady(t *testing.T, base string) {
	t.Helper()
	waitUntil(t, 10*time.Second, func() bool {
		_, _, err := httpStatus(t, base+"/v1/tenants/00000000-0000-4000-8000-000000000000")
		return err == nil
	})
}

func enrollLive(t *testing.T, cpURL string) (string, string) {
	t.Helper()
	var tenant struct {
		ID string `json:"id"`
	}
	code, raw := postJSON(t, cpURL+"/v1/tenants", map[string]any{"name": "Fleet"}, nil)
	if code != http.StatusCreated {
		t.Fatalf("tenant %d %s", code, raw)
	}
	if err := json.Unmarshal(raw, &tenant); err != nil {
		t.Fatal(err)
	}
	var ep struct {
		ID string `json:"id"`
	}
	code, raw = postJSON(t, cpURL+"/v1/tenants/"+tenant.ID+"/endpoints", map[string]any{
		"hostname": "dev", "os": "linux", "endpoint_version": "0.5.0",
	}, map[string]string{"X-Tenant-ID": tenant.ID, "X-Actor": "ada"})
	if code != http.StatusCreated {
		t.Fatalf("enroll %d %s", code, raw)
	}
	if err := json.Unmarshal(raw, &ep); err != nil {
		t.Fatal(err)
	}
	return tenant.ID, ep.ID
}

func engageLive(t *testing.T, cpURL, tenant, scope, scopeID, reason string) control.Command {
	t.Helper()
	var cmd control.Command
	code, raw := postJSON(t, cpURL+"/v1/tenants/"+tenant+"/kills", map[string]string{
		"scope": scope, "scope_id": scopeID, "reason": reason,
	}, map[string]string{"X-Tenant-ID": tenant, "X-Actor": "ada"})
	if code != http.StatusOK {
		t.Fatalf("engage %d %s", code, raw)
	}
	if err := json.Unmarshal(raw, &cmd); err != nil {
		t.Fatal(err)
	}
	return cmd
}

func releaseLive(t *testing.T, cpURL, tenant, id string) {
	t.Helper()
	code, raw := postJSON(t, cpURL+"/v1/tenants/"+tenant+"/kills/"+id+"/release", map[string]any{}, map[string]string{
		"X-Tenant-ID": tenant, "X-Actor": "ada",
	})
	if code != http.StatusOK {
		t.Fatalf("release %d %s", code, raw)
	}
}

func listKillsLive(t *testing.T, cpURL, tenant string) []control.Command {
	t.Helper()
	var cmds []control.Command
	code, raw := getJSON(t, cpURL+"/v1/tenants/"+tenant+"/kills", map[string]string{"X-Tenant-ID": tenant, "X-Actor": "ada"})
	if code != http.StatusOK {
		t.Fatalf("kills %d %s", code, raw)
	}
	if err := json.Unmarshal(raw, &cmds); err != nil {
		t.Fatal(err)
	}
	return cmds
}

func listEventText(t *testing.T, cpURL, tenant, endpoint string) []string {
	t.Helper()
	code, raw := getJSON(t, cpURL+"/v1/tenants/"+tenant+"/endpoints/"+endpoint+"/events", map[string]string{
		"X-Tenant-ID": tenant, "X-Actor": "ada",
	})
	if code != http.StatusOK {
		t.Fatalf("events %d %s", code, raw)
	}
	var events []control.Event
	if err := json.Unmarshal(raw, &events); err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(events))
	for _, ev := range events {
		out = append(out, string(ev.Payload))
	}
	return out
}

func waitAudit(t *testing.T, cpURL, tenant, needle string) {
	t.Helper()
	waitUntil(t, 3*time.Second, func() bool {
		code, raw := getJSON(t, cpURL+"/v1/tenants/"+tenant+"/audit?limit=1000", map[string]string{
			"X-Tenant-ID": tenant, "X-Actor": "ada",
		})
		if code != http.StatusOK {
			return false
		}
		var rows []auditRow
		if err := json.Unmarshal(raw, &rows); err != nil {
			return false
		}
		for _, row := range rows {
			if row.Action == "kill.engage" && strings.Contains(string(row.Payload), needle) {
				return true
			}
		}
		return false
	})
}

func openLocal(t *testing.T, agentURL, family string) liveSession {
	t.Helper()
	code, raw := postJSON(t, agentURL+"/v1/sessions", map[string]string{"family": family}, nil)
	if code != http.StatusCreated {
		t.Fatalf("local session %d %s", code, raw)
	}
	var wrapped control.Session
	if err := json.Unmarshal(raw, &wrapped); err != nil {
		t.Fatal(err)
	}
	return liveSession{ID: wrapped.ID, State: wrapped.State}
}

func getLocal(t *testing.T, agentURL string) liveStatus {
	t.Helper()
	code, raw := getJSON(t, agentURL+"/v1/status", nil)
	if code != http.StatusOK {
		t.Fatalf("status %d %s", code, raw)
	}
	var st liveStatus
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	return st
}

func waitLocal(t *testing.T, agentURL string, pred func(liveStatus) bool) {
	t.Helper()
	waitUntil(t, 3*time.Second, func() bool { return pred(getLocal(t, agentURL)) })
}

func waitUntil(t *testing.T, d time.Duration, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timeout")
}

func postJSON(t *testing.T, url string, body any, headers map[string]string) (int, []byte) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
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

func httpStatus(t *testing.T, url string) (int, []byte, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		return 0, nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = res.Body.Close() }()
	got, err := io.ReadAll(res.Body)
	return res.StatusCode, got, err
}

func getJSON(t *testing.T, url string, headers map[string]string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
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

type gate struct {
	url    string
	target *url.URL
	rp     *httputil.ReverseProxy
	srv    *http.Server
	track  *trackedListener

	mu     sync.Mutex
	open   bool
	bodies []string
}

func newGate(t *testing.T, target string) *gate {
	t.Helper()
	u, err := url.Parse(target)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	g := &gate{target: u, open: true, track: &trackedListener{Listener: ln, conns: map[net.Conn]struct{}{}}}
	g.rp = httputil.NewSingleHostReverseProxy(u)
	g.rp.ErrorLog = log.New(io.Discard, "", 0)
	g.srv = &http.Server{Handler: g, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = g.srv.Serve(g.track) }()
	g.url = "http://" + ln.Addr().String()
	t.Cleanup(func() { _ = g.srv.Close() })
	return g
}

func (g *gate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	open := g.open
	g.mu.Unlock()
	if !open {
		http.Error(w, "down", http.StatusServiceUnavailable)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "read", http.StatusBadRequest)
		return
	}
	_ = r.Body.Close()
	if len(body) > 0 {
		g.mu.Lock()
		g.bodies = append(g.bodies, string(body))
		g.mu.Unlock()
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
	g.rp.ServeHTTP(w, r)
}

func (g *gate) down() {
	g.mu.Lock()
	g.open = false
	g.mu.Unlock()
	g.track.closeAll()
}

func (g *gate) up() {
	g.mu.Lock()
	g.open = true
	g.mu.Unlock()
}

type trackedListener struct {
	net.Listener
	mu    sync.Mutex
	conns map[net.Conn]struct{}
}

func (l *trackedListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	tc := &trackedConn{Conn: c, list: l}
	l.mu.Lock()
	l.conns[c] = struct{}{}
	l.mu.Unlock()
	return tc, nil
}

func (l *trackedListener) closeAll() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for c := range l.conns {
		_ = c.Close()
	}
}

type trackedConn struct {
	net.Conn
	list *trackedListener
	once sync.Once
}

func (c *trackedConn) Close() error {
	c.once.Do(func() {
		c.list.mu.Lock()
		delete(c.list.conns, c.Conn)
		c.list.mu.Unlock()
	})
	return c.Conn.Close()
}
