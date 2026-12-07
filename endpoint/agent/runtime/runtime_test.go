package runtime

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/yansigit/agent-governance/contracts/control"
)

type statusDoc struct {
	BlockedTenant   bool           `json:"blocked_tenant"`
	BlockedEndpoint bool           `json:"blocked_endpoint"`
	Buffered        int            `json:"buffered"`
	Sessions        []LocalSession `json:"sessions"`
}

type fakeCP struct {
	mu       sync.Mutex
	down     bool
	commands []control.Command
	blocks   []control.Block
	bodies   []string
	waiters  []chan struct{}
	srv      *httptest.Server
}

func newFake(t *testing.T) *fakeCP {
	t.Helper()
	f := &fakeCP{}
	mux := http.NewServeMux()
	mux.HandleFunc("/", f.route)
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeCP) route(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	down := f.down
	f.mu.Unlock()
	if down {
		http.Error(w, "down", http.StatusServiceUnavailable)
		return
	}
	switch {
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/sessions"):
		f.createSession(w, r)
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/control"):
		f.control(w, r)
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/events"):
		f.events(w, r)
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/kill-acks"):
		f.ack(w, r)
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/kills"):
		f.engage(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeCP) createSession(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Family string `json:"family"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusCreated, control.Session{
		ID: newID(), EndpointID: "ep", Family: body.Family, State: control.StateRunning, StartedAt: time.Now().UTC(),
	})
}

func (f *fakeCP) control(w http.ResponseWriter, r *http.Request) {
	wait := 0
	if v := r.URL.Query().Get("wait_ms"); v != "" {
		_, _ = fmtSscan(v, &wait)
	}
	if view, ok := f.snapshotIfReady(); ok || wait == 0 {
		writeJSON(w, http.StatusOK, view)
		return
	}
	ch := make(chan struct{})
	f.mu.Lock()
	f.waiters = append(f.waiters, ch)
	view, ready := f.snapshotLocked()
	f.mu.Unlock()
	if ready {
		writeJSON(w, http.StatusOK, view)
		return
	}
	timer := time.NewTimer(time.Duration(wait) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ch:
	case <-timer.C:
	case <-r.Context().Done():
		return
	}
	view, _ = f.snapshotIfReady()
	writeJSON(w, http.StatusOK, view)
}

func (f *fakeCP) events(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.bodies = append(f.bodies, string(raw))
	f.mu.Unlock()
	writeJSON(w, http.StatusAccepted, map[string]int{"stored": 1})
}

func (f *fakeCP) ack(w http.ResponseWriter, r *http.Request) {
	var body control.AckRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	kept := f.commands[:0]
	for _, cmd := range f.commands {
		if cmd.ID != body.CommandID {
			kept = append(kept, cmd)
		}
	}
	f.commands = kept
	f.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]bool{"first": true})
}

func (f *fakeCP) engage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Scope   string `json:"scope"`
		ScopeID string `json:"scope_id"`
		Reason  string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad", http.StatusBadRequest)
		return
	}
	cmd := control.Command{
		ID: newID(), Scope: body.Scope, ScopeID: body.ScopeID, Reason: body.Reason,
		IssuedAt: time.Now().UTC(), Created: true,
	}
	f.mu.Lock()
	f.commands = append(f.commands, cmd)
	if body.Scope == control.ScopeEndpoint || body.Scope == control.ScopeTenant || body.Scope == control.ScopeTeam {
		f.blocks = append(f.blocks, control.Block{
			CommandID: cmd.ID, Scope: body.Scope, ScopeID: body.ScopeID, IssuedAt: cmd.IssuedAt,
		})
	}
	f.mu.Unlock()
	f.wake()
	writeJSON(w, http.StatusOK, cmd)
}

func (f *fakeCP) snapshotIfReady() (control.View, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.snapshotLocked()
}

func (f *fakeCP) snapshotLocked() (control.View, bool) {
	view := control.View{
		AsOf:     time.Now().UTC(),
		Blocks:   append([]control.Block(nil), f.blocks...),
		Commands: append([]control.Command(nil), f.commands...),
	}
	if view.Blocks == nil {
		view.Blocks = []control.Block{}
	}
	if view.Commands == nil {
		view.Commands = []control.Command{}
	}
	return view, len(f.commands) > 0 || len(f.blocks) > 0
}

func (f *fakeCP) wake() {
	f.mu.Lock()
	ws := f.waiters
	f.waiters = nil
	f.mu.Unlock()
	for _, ch := range ws {
		close(ch)
	}
}

func (f *fakeCP) setDown(v bool) {
	f.mu.Lock()
	f.down = v
	f.mu.Unlock()
}

func (f *fakeCP) addSessionKill(sessionID string) {
	cmd := control.Command{
		ID: newID(), Scope: control.ScopeSession, ScopeID: sessionID, IssuedAt: time.Now().UTC(),
	}
	f.mu.Lock()
	f.commands = append(f.commands, cmd)
	f.mu.Unlock()
	f.wake()
}

func (f *fakeCP) release() {
	f.mu.Lock()
	f.commands = nil
	f.blocks = nil
	f.mu.Unlock()
	f.wake()
}

func fmtSscan(s string, n *int) (int, error) {
	var v int
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, io.EOF
		}
		v = v*10 + int(c-'0')
	}
	*n = v
	return 1, nil
}

func startAgent(t *testing.T, f *fakeCP, max int) (*Agent, string) {
	t.Helper()
	dir := t.TempDir()
	a, err := Start(t.Context(), Config{
		ControlURL: f.srv.URL,
		TenantID:   "tenant-1",
		EndpointID: "endpoint-1",
		Actor:      "ada",
		StateDir:   dir,
		BufferMax:  max,
		WaitMS:     300,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	return a, dir
}

func postJSON(t *testing.T, url string, body any) (int, []byte) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.Post(url, "application/json", bytes.NewReader(raw))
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

func getStatus(t *testing.T, addr string) statusDoc {
	t.Helper()
	res, err := http.Get(addr + "/v1/status")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var doc statusDoc
	if err := json.NewDecoder(res.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	return doc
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

func TestTeamBlockStopsSessions(t *testing.T) {
	f := newFake(t)
	a, _ := startAgent(t, f, 20)
	status, raw := postJSON(t, a.Addr()+"/v1/sessions", map[string]string{"family": "claude-code"})
	if status != http.StatusCreated {
		t.Fatalf("start %d %s", status, raw)
	}
	f.mu.Lock()
	f.blocks = []control.Block{{
		CommandID: "team-1", Scope: control.ScopeTeam, ScopeID: "platform", IssuedAt: time.Now().UTC(),
	}}
	f.commands = []control.Command{{
		ID: "team-1", Scope: control.ScopeTeam, ScopeID: "platform", IssuedAt: time.Now().UTC(),
	}}
	f.mu.Unlock()
	f.wake()
	waitUntil(t, 3*time.Second, func() bool {
		st := getStatus(t, a.Addr())
		return st.BlockedEndpoint && !running(st)
	})
	status, _ = postJSON(t, a.Addr()+"/v1/sessions", map[string]string{"family": "codex"})
	if status != http.StatusConflict {
		t.Fatalf("blocked start = %d", status)
	}
}

func TestAgentStopsSessionAndBlocksUntilRelease(t *testing.T) {
	f := newFake(t)
	a, dir := startAgent(t, f, 20)
	status, raw := postJSON(t, a.Addr()+"/v1/sessions", map[string]string{"family": "claude-code"})
	if status != http.StatusCreated {
		t.Fatalf("start %d %s", status, raw)
	}
	var sess control.Session
	if err := json.Unmarshal(raw, &sess); err != nil {
		t.Fatal(err)
	}
	f.addSessionKill(sess.ID)
	waitUntil(t, 3*time.Second, func() bool {
		killed := false
		for _, s := range getStatus(t, a.Addr()).Sessions {
			if s.ID == sess.ID && s.State == control.StateKilled {
				killed = true
			}
		}
		if !killed {
			return false
		}
		block := readBlock(t, dir)
		return !block.Endpoint && !block.Tenant && slices.Contains(block.Sessions, sess.ID)
	})
	status, raw = postJSON(t, a.Addr()+"/v1/sessions", map[string]string{"family": "codex"})
	if status != http.StatusCreated {
		t.Fatalf("second start %d %s", status, raw)
	}
	var other control.Session
	if err := json.Unmarshal(raw, &other); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.commands = append(f.commands, control.Command{
		ID: newID(), Scope: control.ScopeEndpoint, ScopeID: "endpoint-1", IssuedAt: time.Now().UTC(),
	})
	f.blocks = []control.Block{{
		CommandID: "b", Scope: control.ScopeEndpoint, ScopeID: "endpoint-1", IssuedAt: time.Now().UTC(),
	}}
	f.mu.Unlock()
	f.wake()
	waitUntil(t, 3*time.Second, func() bool {
		st := getStatus(t, a.Addr())
		return st.BlockedEndpoint && !running(st)
	})
	status, _ = postJSON(t, a.Addr()+"/v1/sessions", map[string]string{"family": "grok"})
	if status != http.StatusConflict {
		t.Fatalf("blocked start = %d", status)
	}
	waitUntil(t, 3*time.Second, func() bool {
		return readBlock(t, dir).Endpoint
	})
	f.release()
	waitUntil(t, 3*time.Second, func() bool {
		st := getStatus(t, a.Addr())
		if st.BlockedEndpoint || st.BlockedTenant {
			return false
		}
		block := readBlock(t, dir)
		return !block.Endpoint && !block.Tenant
	})
	status, raw = postJSON(t, a.Addr()+"/v1/sessions", map[string]string{"family": "agy"})
	if status != http.StatusCreated {
		t.Fatalf("after release %d %s", status, raw)
	}
}

func readBlock(t *testing.T, dir string) blockFile {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "kill-block.json"))
	if err != nil {
		t.Fatal(err)
	}
	var body blockFile
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	return body
}

func running(st statusDoc) bool {
	for _, s := range st.Sessions {
		if s.State == control.StateRunning {
			return true
		}
	}
	return false
}

func TestAgentRedactsBeforeSendAndBuffersOffline(t *testing.T) {
	secret := "AKIA" + "IOSFODNN7EXAMPLE"
	f := newFake(t)
	a, dir := startAgent(t, f, 4)
	body := map[string]any{
		"kind": control.EventToolCall,
		"payload": map[string]any{
			"args":     "token count is 4096 and key " + secret,
			"note":     "the password policy requires 12 characters",
			"password": "hunter2secret",
		},
	}
	status, raw := postJSON(t, a.Addr()+"/v1/events", body)
	if status != http.StatusAccepted {
		t.Fatalf("event %d %s", status, raw)
	}
	waitUntil(t, 3*time.Second, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.bodies) > 0
	})
	f.mu.Lock()
	got := strings.Join(f.bodies, "\n")
	f.mu.Unlock()
	if strings.Contains(got, secret) || strings.Contains(got, "hunter2secret") {
		t.Fatalf("secret left the endpoint: %s", got)
	}
	if !strings.Contains(got, "token count is 4096") || !strings.Contains(got, "password policy") {
		t.Fatalf("benign text dropped: %s", got)
	}
	f.setDown(true)
	marker := "offline-benign-marker"
	status, raw = postJSON(t, a.Addr()+"/v1/events", map[string]any{
		"kind":    control.EventToolCall,
		"payload": map[string]any{"args": marker + " " + secret},
	})
	if status != http.StatusAccepted {
		t.Fatalf("buffer %d %s", status, raw)
	}
	disk, err := os.ReadFile(filepath.Join(dir, "outbox.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(disk), secret) || !strings.Contains(string(disk), marker) {
		t.Fatalf("disk = %s", disk)
	}
	f.mu.Lock()
	before := len(f.bodies)
	f.mu.Unlock()
	time.Sleep(40 * time.Millisecond)
	f.mu.Lock()
	if len(f.bodies) != before {
		f.mu.Unlock()
		t.Fatal("event flushed while disconnected")
	}
	f.mu.Unlock()
	f.setDown(false)
	waitUntil(t, 3*time.Second, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return strings.Contains(strings.Join(f.bodies, "\n"), marker) && !strings.Contains(strings.Join(f.bodies, "\n"), secret)
	})
}

func TestEventBackpressureLeavesKillQueueable(t *testing.T) {
	f := newFake(t)
	f.setDown(true)
	a, _ := startAgent(t, f, 1)
	status, raw := postJSON(t, a.Addr()+"/v1/sessions", map[string]string{"family": "claude-code"})
	if status != http.StatusServiceUnavailable {
		t.Fatalf("start while down %d %s", status, raw)
	}
	ev := map[string]any{"kind": control.EventToolCall, "payload": map[string]string{"args": "token count is 1"}}
	status, raw = postJSON(t, a.Addr()+"/v1/events", ev)
	if status != http.StatusAccepted {
		t.Fatalf("first %d %s", status, raw)
	}
	status, raw = postJSON(t, a.Addr()+"/v1/events", ev)
	if status != http.StatusTooManyRequests {
		t.Fatalf("second %d %s", status, raw)
	}
	// The event cap is full. A local stop must still be queued.
	// There is no running session; stop still engages the endpoint block.
	status, raw = postJSON(t, a.Addr()+"/v1/stop", map[string]string{"scope": "endpoint"})
	if status != http.StatusOK {
		t.Fatalf("stop %d %s", status, raw)
	}
	st := getStatus(t, a.Addr())
	if !st.BlockedEndpoint || st.Buffered < 2 {
		t.Fatalf("status %+v", st)
	}
}

func startSleep(t *testing.T) *exec.Cmd {
	t.Helper()
	cmd := exec.Command("sleep", "120")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-done
	})
	return cmd
}

func TestStopSignalsRecordedProcess(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("process identity is read from /proc")
	}
	f := newFake(t)
	agent, _ := startAgent(t, f, 10)
	cmd := startSleep(t)
	code, body := postJSON(t, agent.Addr()+"/v1/sessions", map[string]any{
		"family": "claude-code", "pid": cmd.Process.Pid,
	})
	if code != http.StatusCreated {
		t.Fatalf("start %d %s", code, body)
	}
	var sess control.Session
	if err := json.Unmarshal(body, &sess); err != nil {
		t.Fatal(err)
	}
	code, body = postJSON(t, agent.Addr()+"/v1/stop", map[string]any{
		"scope": "session", "session_id": sess.ID,
	})
	if code != http.StatusOK {
		t.Fatalf("stop %d %s", code, body)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if err := cmd.Process.Signal(syscall.Signal(0)); err != nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("sleep still running after the session kill")
}

func TestStopDoesNotSignalWhenProcessIdentityChanged(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("process identity is read from /proc")
	}
	f := newFake(t)
	agent, _ := startAgent(t, f, 10)
	cmd := startSleep(t)
	code, body := postJSON(t, agent.Addr()+"/v1/sessions", map[string]any{
		"family": "codex", "pid": cmd.Process.Pid,
	})
	if code != http.StatusCreated {
		t.Fatalf("start %d %s", code, body)
	}
	var sess control.Session
	if err := json.Unmarshal(body, &sess); err != nil {
		t.Fatal(err)
	}
	agent.table.mu.Lock()
	for _, s := range agent.table.sessions {
		s.procStamp = "not-this-process"
	}
	agent.table.mu.Unlock()
	code, body = postJSON(t, agent.Addr()+"/v1/stop", map[string]any{
		"scope": "session", "session_id": sess.ID,
	})
	if code != http.StatusOK {
		t.Fatalf("stop %d %s", code, body)
	}
	time.Sleep(200 * time.Millisecond)
	if err := cmd.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatalf("process was signalled despite a stale identity: %v", err)
	}
}

func TestStartRejectsUnidentifiedPID(t *testing.T) {
	f := newFake(t)
	agent, _ := startAgent(t, f, 10)
	code, body := postJSON(t, agent.Addr()+"/v1/sessions", map[string]any{
		"family": "agy", "pid": 1,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("pid 1 status %d %s", code, body)
	}
	code, body = postJSON(t, agent.Addr()+"/v1/sessions", map[string]any{
		"family": "agy", "pid": os.Getpid(),
	})
	if code != http.StatusBadRequest {
		t.Fatalf("own pid status %d %s", code, body)
	}
}
