package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/SYProds/agent-governance/contracts/control"
	"github.com/SYProds/agent-governance/contracts/redact"
	"github.com/SYProds/agent-governance/endpoint/agent/stream"
	"github.com/SYProds/agent-governance/observability"
	"go.opentelemetry.io/otel/attribute"
)

const (
	defaultBuffer = 1000
	defaultWaitMS = 2000
	flushIdle     = 15 * time.Millisecond
	backoffStart  = 20 * time.Millisecond
	backoffMax    = time.Second
)

// Config is how the endpoint agent reaches the control plane.
type Config struct {
	ControlURL string
	TenantID   string
	EndpointID string
	Actor      string
	StateDir   string
	ListenAddr string
	AddrFile   string
	BufferMax  int
	WaitMS     int
	// Transport, when set, authenticates every call (an Auth0 M2M bearer
	// token). The control plane then takes tenant and actor from the token,
	// so the legacy X-Tenant-ID and X-Actor headers are not sent.
	Transport http.RoundTripper
}

// Agent polls the control plane for kill commands, stops local sessions,
// and streams redacted events. The local API is loopback only.
type Agent struct {
	cfg    Config
	table  *Table
	buf    *stream.Buffer
	client *http.Client
	srv    *http.Server
	addr   string

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	applyMu sync.Mutex
	mu      sync.Mutex
	stopped map[string]struct{}
	acked   map[string]struct{}
}

// Start listens on the loopback API and begins the control and flush loops.
func Start(parent context.Context, cfg Config) (*Agent, error) {
	cfg.ControlURL = strings.TrimRight(strings.TrimSpace(cfg.ControlURL), "/")
	if cfg.ControlURL == "" || cfg.TenantID == "" || cfg.EndpointID == "" || cfg.StateDir == "" {
		return nil, fmt.Errorf("%w: config", ErrInvalid)
	}
	if cfg.Actor == "" {
		cfg.Actor = "endpoint-agent"
	}
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = "127.0.0.1:0"
	}
	if cfg.BufferMax < 1 {
		cfg.BufferMax = defaultBuffer
	}
	if cfg.WaitMS < 0 || cfg.WaitMS > 20000 {
		return nil, fmt.Errorf("%w: wait", ErrInvalid)
	}
	if cfg.WaitMS == 0 {
		cfg.WaitMS = defaultWaitMS
	}
	host, _, err := net.SplitHostPort(cfg.ListenAddr)
	if err != nil {
		return nil, fmt.Errorf("%w: listen", ErrInvalid)
	}
	if host != "127.0.0.1" && host != "localhost" {
		return nil, fmt.Errorf("%w: listen", ErrInvalid)
	}
	buf, err := stream.Open(cfg.StateDir, cfg.BufferMax)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(parent)
	a := &Agent{
		cfg:     cfg,
		table:   NewTable(),
		buf:     buf,
		ctx:     ctx,
		cancel:  cancel,
		stopped: map[string]struct{}{},
		acked:   map[string]struct{}{},
	}
	wait := time.Duration(cfg.WaitMS) * time.Millisecond
	a.client = &http.Client{Timeout: wait + 5*time.Second, Transport: observability.Transport("endpoint", cfg.Transport)}
	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		cancel()
		return nil, err
	}
	a.addr = "http://" + ln.Addr().String()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/sessions", a.handleStart)
	mux.HandleFunc("GET /v1/sessions", a.handleSessions)
	mux.HandleFunc("GET /v1/status", a.handleStatus)
	mux.HandleFunc("POST /v1/events", a.handleEvent)
	mux.HandleFunc("POST /v1/stop", a.handleStop)
	a.srv = &http.Server{Handler: observability.Wrap("endpoint", mux), ReadHeaderTimeout: 5 * time.Second}
	if cfg.AddrFile != "" {
		if err := os.WriteFile(cfg.AddrFile, []byte(a.addr+"\n"), 0o600); err != nil {
			cancel()
			_ = ln.Close()
			return nil, err
		}
	}
	go func() {
		err := a.srv.Serve(ln)
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			cancel()
		}
	}()
	a.wg.Add(2)
	go func() { defer a.wg.Done(); a.pollLoop() }()
	go func() { defer a.wg.Done(); a.flushLoop() }()
	a.publishBlock()
	return a, nil
}

// Addr is the loopback base URL.
func (a *Agent) Addr() string { return a.addr }

// Close stops the loops and the local API.
func (a *Agent) Close() error {
	a.cancel()
	shut, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := a.srv.Shutdown(shut)
	a.wg.Wait()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func (a *Agent) pollLoop() {
	backoff := backoffStart
	for {
		if a.ctx.Err() != nil {
			return
		}
		var view control.View
		_, err := a.do(a.ctx, http.MethodGet, a.controlURL(a.cfg.WaitMS), nil, &view)
		if err != nil {
			if !a.sleep(backoff) {
				return
			}
			if backoff < backoffMax {
				backoff *= 2
			}
			continue
		}
		backoff = backoffStart
		a.apply(view)
		pause := 5 * time.Millisecond
		if len(view.Commands) == 0 {
			pause = 200 * time.Millisecond
		}
		if !a.sleep(pause) {
			return
		}
	}
}

func (a *Agent) flushLoop() {
	backoff := backoffStart
	for {
		if a.ctx.Err() != nil {
			return
		}
		item, ok := a.buf.Peek()
		if !ok {
			if !a.sleep(flushIdle) {
				return
			}
			continue
		}
		if err := a.sendItem(item); err != nil {
			if !a.sleep(backoff) {
				return
			}
			if backoff < backoffMax {
				backoff *= 2
			}
			continue
		}
		backoff = backoffStart
		a.buf.Pop()
	}
}

func (a *Agent) sleep(d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-a.ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (a *Agent) apply(view control.View) {
	a.applyMu.Lock()
	defer a.applyMu.Unlock()
	serverTenant, serverEndpoint := false, false
	for _, b := range view.Blocks {
		switch b.Scope {
		case control.ScopeTenant:
			serverTenant = true
		case control.ScopeEndpoint, control.ScopeTeam:
			// A team block is delivered only to endpoints in that team.
			serverEndpoint = true
		}
	}
	a.table.Apply(serverTenant, serverEndpoint, view.AsOf)
	now := time.Now().UTC()
	blockedT, blockedE := a.table.Blocked()
	var stoppedAll []string
	if blockedT || blockedE {
		stoppedAll = a.table.StopAll(now)
		for _, id := range stoppedAll {
			a.emitStop(id)
		}
	}
	for _, cmd := range view.Commands {
		if _, done := a.acked[cmd.ID]; done {
			continue
		}
		stoppedAll = a.applyCommand(cmd, now, stoppedAll)
	}
	a.publishBlock()
}

func (a *Agent) applyCommand(cmd control.Command, now time.Time, stoppedAll []string) []string {
	ctx := observability.ContextFromTraceParent(a.ctx, cmd.TraceParent)
	ctx, span := observability.Start(ctx, "endpoint.kill.apply",
		attribute.String("governance.component", "endpoint"),
		attribute.String("kill.scope", cmd.Scope),
		attribute.String("kill.command_id", cmd.ID),
	)
	defer span.End()
	var ids []string
	if cmd.Scope == control.ScopeSession {
		a.table.Stop(cmd.ScopeID, now)
		a.emitStop(cmd.ScopeID)
		ids = []string{cmd.ScopeID}
	} else if len(stoppedAll) > 0 {
		ids = append([]string(nil), stoppedAll...)
	} else {
		ids = a.table.StopAll(now)
		for _, id := range ids {
			a.emitStop(id)
		}
		stoppedAll = ids
	}
	raw, err := json.Marshal(control.AckRequest{
		CommandID: cmd.ID, StoppedSessionIDs: ids, StoppedAt: now,
	})
	if err != nil {
		span.RecordError(err)
		return stoppedAll
	}
	if err := a.buf.Push(stream.Item{Op: stream.OpAck, Body: raw}); err != nil {
		span.RecordError(err)
		return stoppedAll
	}
	a.acked[cmd.ID] = struct{}{}
	observability.Info(ctx, "endpoint applied kill", "scope", cmd.Scope, "command_id", cmd.ID)
	return stoppedAll
}

func (a *Agent) emitStop(id string) {
	a.mu.Lock()
	if _, ok := a.stopped[id]; ok {
		a.mu.Unlock()
		return
	}
	a.stopped[id] = struct{}{}
	a.mu.Unlock()
	payload, err := json.Marshal(map[string]string{"session_id": id, "reason": "killed"})
	if err != nil {
		return
	}
	_ = a.enqueue(control.Event{
		SessionID: id, Kind: control.EventSessionStop, Payload: payload, OccurredAt: time.Now().UTC(),
	})
}

func (a *Agent) enqueue(ev control.Event) error {
	if ev.ID == "" {
		ev.ID = newID()
	}
	if ev.OccurredAt.IsZero() {
		ev.OccurredAt = time.Now().UTC()
	}
	if len(ev.Payload) == 0 {
		ev.Payload = []byte("{}")
	}
	red, err := redact.JSON(ev.Payload)
	if err != nil {
		return err
	}
	ev.Payload = red
	raw, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	return a.buf.Push(stream.Item{Op: stream.OpEvent, Body: raw})
}

type localStop struct {
	Scope             string    `json:"scope"`
	ScopeID           string    `json:"scope_id"`
	Reason            string    `json:"reason"`
	StoppedSessionIDs []string  `json:"stopped_session_ids"`
	StoppedAt         time.Time `json:"stopped_at"`
}

func (a *Agent) stopLocal(scope, sessionID string) ([]string, error) {
	scope, err := control.ParseScope(scope)
	if err != nil {
		return nil, fmt.Errorf("%w: scope", ErrInvalid)
	}
	now := time.Now().UTC()
	var stopped []string
	var scopeID string
	switch scope {
	case control.ScopeEndpoint:
		a.table.BlockLocal(scope)
		stopped = a.table.StopAll(now)
		scopeID = a.cfg.EndpointID
	case control.ScopeTenant:
		a.table.BlockLocal(scope)
		stopped = a.table.StopAll(now)
		scopeID = a.cfg.TenantID
	case control.ScopeSession:
		if sessionID == "" || !a.table.Stop(sessionID, now) {
			return nil, ErrNotFound
		}
		stopped = []string{sessionID}
		scopeID = sessionID
	default:
		return nil, fmt.Errorf("%w: scope", ErrInvalid)
	}
	for _, id := range stopped {
		a.emitStop(id)
	}
	a.publishBlock()
	raw, err := json.Marshal(localStop{
		Scope: scope, ScopeID: scopeID, Reason: "agentctl stop",
		StoppedSessionIDs: stopped, StoppedAt: now,
	})
	if err != nil {
		return stopped, err
	}
	if err := a.buf.Push(stream.Item{Op: stream.OpLocalStop, Body: raw}); err != nil {
		return stopped, err
	}
	return stopped, nil
}

func (a *Agent) sendItem(item stream.Item) error {
	switch item.Op {
	case stream.OpEvent:
		_, err := a.do(a.ctx, http.MethodPost, a.eventsURL(), map[string]any{
			"events": []json.RawMessage{item.Body},
		}, nil)
		return err
	case stream.OpAck:
		_, err := a.do(a.ctx, http.MethodPost, a.ackURL(), json.RawMessage(item.Body), nil)
		return err
	case stream.OpLocalStop:
		var body localStop
		if err := json.Unmarshal(item.Body, &body); err != nil {
			return err
		}
		var cmd control.Command
		if _, err := a.do(a.ctx, http.MethodPost, a.killURL(), map[string]any{
			"scope": body.Scope, "scope_id": body.ScopeID, "reason": body.Reason,
		}, &cmd); err != nil {
			return err
		}
		_, err := a.do(a.ctx, http.MethodPost, a.ackURL(), control.AckRequest{
			CommandID: cmd.ID, StoppedSessionIDs: body.StoppedSessionIDs, StoppedAt: body.StoppedAt,
		}, nil)
		return err
	default:
		return nil
	}
}

func (a *Agent) do(ctx context.Context, method, url string, body any, dst any) (int, error) {
	var r io.Reader
	switch b := body.(type) {
	case nil:
	case json.RawMessage:
		r = bytes.NewReader(b)
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			return 0, err
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, r)
	if err != nil {
		return 0, err
	}
	if a.cfg.Transport == nil {
		req.Header.Set("X-Tenant-ID", a.cfg.TenantID)
		req.Header.Set("X-Actor", a.cfg.Actor)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := a.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return res.StatusCode, err
	}
	if res.StatusCode >= 300 {
		return res.StatusCode, fmt.Errorf("control plane status %d", res.StatusCode)
	}
	if dst != nil && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, dst); err != nil {
			return res.StatusCode, err
		}
	}
	return res.StatusCode, nil
}

func (a *Agent) base() string { return a.cfg.ControlURL }

func (a *Agent) controlURL(wait int) string {
	return fmt.Sprintf("%s/v1/tenants/%s/endpoints/%s/control?wait_ms=%d", a.base(), a.cfg.TenantID, a.cfg.EndpointID, wait)
}

func (a *Agent) eventsURL() string {
	return fmt.Sprintf("%s/v1/tenants/%s/endpoints/%s/events", a.base(), a.cfg.TenantID, a.cfg.EndpointID)
}

func (a *Agent) ackURL() string {
	return fmt.Sprintf("%s/v1/tenants/%s/endpoints/%s/kill-acks", a.base(), a.cfg.TenantID, a.cfg.EndpointID)
}

func (a *Agent) killURL() string {
	return fmt.Sprintf("%s/v1/tenants/%s/kills", a.base(), a.cfg.TenantID)
}

func (a *Agent) sessionURL() string {
	return fmt.Sprintf("%s/v1/tenants/%s/endpoints/%s/sessions", a.base(), a.cfg.TenantID, a.cfg.EndpointID)
}
