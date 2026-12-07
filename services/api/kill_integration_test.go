//go:build integration

package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/yansigit/agent-governance/contracts/control"
)

func TestTeamKillIsScopedToTheTeam(t *testing.T) {
	reset(t)
	c := newClient(t, nil)
	var tenant struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(c.must(http.MethodPost, "/v1/tenants", map[string]any{"name": "Fleet"}), &tenant); err != nil {
		t.Fatal(err)
	}
	c.tenant = tenant.ID
	var platform, research struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(c.must(http.MethodPost, "/v1/tenants/"+c.tenant+"/endpoints", map[string]any{
		"hostname": "platform-1", "os": "linux", "endpoint_version": "0.5.0", "team_id": "platform",
	}), &platform); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(c.must(http.MethodPost, "/v1/tenants/"+c.tenant+"/endpoints", map[string]any{
		"hostname": "research-1", "os": "linux", "endpoint_version": "0.5.0", "team_id": "research",
	}), &research); err != nil {
		t.Fatal(err)
	}
	openSession(t, c, platform.ID, "claude-code")
	openSession(t, c, research.ID, "codex")
	cmd := engage(t, c, control.ScopeTeam, "platform", "stop the team")
	if cmd.Scope != control.ScopeTeam || !cmd.Created {
		t.Fatalf("cmd %+v", cmd)
	}
	view := controlView(t, c, platform.ID, 0)
	if len(view.Blocks) != 1 || view.Blocks[0].Scope != control.ScopeTeam {
		t.Fatalf("platform view %+v", view)
	}
	other := controlView(t, c, research.ID, 0)
	if len(other.Blocks) != 0 {
		t.Fatalf("research view %+v", other)
	}
	release(t, c, cmd.ID)
	cleared := controlView(t, c, platform.ID, 0)
	if len(cleared.Blocks) != 0 {
		t.Fatalf("after release %+v", cleared)
	}
}

func TestKillSwitchBlocksAndAudits(t *testing.T) {
	reset(t)
	c := newClient(t, nil)
	var tenant struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(c.must(http.MethodPost, "/v1/tenants", map[string]any{"name": "Fleet"}), &tenant); err != nil {
		t.Fatal(err)
	}
	c.tenant = tenant.ID
	epA := enroll(t, c, "a")
	epB := enroll(t, c, "b")
	sessA := openSession(t, c, epA, "claude-code")
	sessB := openSession(t, c, epA, "cursor")
	if sessB.Family != "grok" {
		t.Fatalf("family = %s", sessB.Family)
	}
	openSession(t, c, epB, "codex")

	cmd := engage(t, c, control.ScopeSession, sessA.ID, "stop one session")
	if !cmd.Created {
		t.Fatal("expected a new session kill")
	}
	view := controlView(t, c, epA, 0)
	if len(view.Blocks) != 0 || len(view.Commands) != 1 || view.Commands[0].Scope != control.ScopeSession {
		t.Fatalf("view = %+v", view)
	}
	again := openSession(t, c, epA, "opencode")
	if again.State != control.StateRunning {
		t.Fatal("session kill blocked another session")
	}
	ack(t, c, epA, cmd.ID, []string{sessA.ID})
	if got := sessionByID(t, c, epA, sessA.ID); got.State != control.StateKilled {
		t.Fatalf("acked session = %+v", got)
	}
	if got := sessionByID(t, c, epA, sessB.ID); got.State != control.StateRunning {
		t.Fatalf("other session = %+v", got)
	}

	endCmd := engage(t, c, control.ScopeEndpoint, epA, "stop the machine")
	status, body, _ := c.do(http.MethodPost, "/v1/tenants/"+c.tenant+"/endpoints/"+epA+"/sessions", map[string]string{"family": "agy"}, "")
	if status != http.StatusConflict || !strings.Contains(string(body), "blocked") {
		t.Fatalf("new session under endpoint kill: %d %s", status, body)
	}
	status, _, _ = c.do(http.MethodPost, "/v1/tenants/"+c.tenant+"/endpoints/"+epB+"/sessions", map[string]string{"family": "agy"}, "")
	if status != http.StatusCreated {
		t.Fatalf("other endpoint status %d", status)
	}
	dup := engage(t, c, control.ScopeEndpoint, epA, "stop the machine")
	if dup.Created || dup.ID != endCmd.ID {
		t.Fatalf("duplicate engage = %+v", dup)
	}
	ack(t, c, epA, endCmd.ID, nil)
	if got := sessionByID(t, c, epA, sessB.ID); got.State != control.StateKilled {
		t.Fatalf("endpoint kill left %+v", got)
	}
	release(t, c, endCmd.ID)
	release(t, c, endCmd.ID)
	if _, err := json.Marshal(openSession(t, c, epA, "codex")); err != nil {
		t.Fatal(err)
	}

	tenantCmd := engage(t, c, control.ScopeTenant, "", "stop the tenant")
	if tenantCmd.ScopeID != c.tenant {
		t.Fatalf("tenant scope id %s", tenantCmd.ScopeID)
	}
	viewA := controlView(t, c, epA, 0)
	viewB := controlView(t, c, epB, 0)
	if len(viewA.Commands) != 1 || len(viewB.Commands) != 1 || len(viewA.Blocks) != 1 || len(viewB.Blocks) != 1 {
		t.Fatalf("fanout a=%+v b=%+v", viewA, viewB)
	}
	status, _, _ = c.do(http.MethodPost, "/v1/tenants/"+c.tenant+"/endpoints/"+epB+"/sessions", map[string]string{"family": "agy"}, "")
	if status != http.StatusConflict {
		t.Fatalf("tenant kill did not block B: %d", status)
	}
	ack(t, c, epA, tenantCmd.ID, nil)
	ack(t, c, epB, tenantCmd.ID, nil)
	release(t, c, tenantCmd.ID)

	if err := json.Unmarshal(c.must(http.MethodGet, "/v1/tenants/"+c.tenant+"/audit/verify", nil), new(map[string]any)); err != nil {
		t.Fatal(err)
	}
	entries := listAudit(t, c, "")
	counts := map[string]int{}
	for _, e := range entries {
		counts[e.Action]++
	}
	if counts["kill.engage"] < 3 || counts["kill.release"] < 2 || counts["kill.ack"] < 4 {
		t.Fatalf("audit counts %+v", counts)
	}
	endpointEngages := 0
	for _, e := range entries {
		if e.Action == "kill.engage" && strings.Contains(string(e.Payload), `"scope":"endpoint"`) {
			endpointEngages++
		}
	}
	if endpointEngages != 1 {
		t.Fatalf("endpoint engages = %d, want 1 (idempotent)", endpointEngages)
	}
	releases := 0
	for _, e := range entries {
		if e.Action == "kill.release" && e.Target == endCmd.ID {
			releases++
		}
	}
	if releases != 1 {
		t.Fatalf("releases of endpoint kill = %d", releases)
	}
}

func TestKillLongPollWakes(t *testing.T) {
	reset(t)
	c := newClient(t, nil)
	var tenant struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(c.must(http.MethodPost, "/v1/tenants", map[string]any{"name": "Fleet"}), &tenant); err != nil {
		t.Fatal(err)
	}
	c.tenant = tenant.ID
	ep := enroll(t, c, "a")
	type result struct {
		status int
		body   []byte
		at     time.Time
	}
	done := make(chan result, 1)
	start := time.Now()
	go func() {
		status, body, _ := c.do(http.MethodGet, "/v1/tenants/"+c.tenant+"/endpoints/"+ep+"/control?wait_ms=4000", nil, "")
		done <- result{status: status, body: body, at: time.Now()}
	}()
	time.Sleep(30 * time.Millisecond)
	engage(t, c, control.ScopeEndpoint, ep, "wake")
	select {
	case res := <-done:
		if res.status != http.StatusOK {
			t.Fatalf("poll %d %s", res.status, res.body)
		}
		if res.at.Sub(start) > time.Second {
			t.Fatalf("long poll took %s", res.at.Sub(start))
		}
		var view control.View
		if err := json.Unmarshal(res.body, &view); err != nil {
			t.Fatal(err)
		}
		if len(view.Commands) != 1 || view.Commands[0].Scope != control.ScopeEndpoint {
			t.Fatalf("view = %+v", view)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("long poll was not woken")
	}
}

func TestEventIngestRedactsAndKeepsBenign(t *testing.T) {
	reset(t)
	c := newClient(t, nil)
	var tenant struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(c.must(http.MethodPost, "/v1/tenants", map[string]any{"name": "Fleet"}), &tenant); err != nil {
		t.Fatal(err)
	}
	c.tenant = tenant.ID
	ep := enroll(t, c, "a")
	secret := "AKIA" + "IOSFODNN7EXAMPLE"
	id := "11111111-1111-4111-8111-111111111111"
	payload := map[string]any{
		"args":     "token count is 4096 key " + secret,
		"note":     "the password policy requires 12 characters",
		"password": "hunter2secret",
		"card":     "4242424242424241",
		"path":     "/src/main.go",
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"events": []map[string]any{{
		"id": id, "kind": control.EventToolCall, "payload": json.RawMessage(raw),
	}}}
	var stored struct {
		Stored int `json:"stored"`
	}
	if err := json.Unmarshal(c.must(http.MethodPost, "/v1/tenants/"+c.tenant+"/endpoints/"+ep+"/events", body), &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Stored != 1 {
		t.Fatalf("stored %d", stored.Stored)
	}
	if err := json.Unmarshal(c.must(http.MethodPost, "/v1/tenants/"+c.tenant+"/endpoints/"+ep+"/events", body), &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Stored != 0 {
		t.Fatalf("replay stored %d", stored.Stored)
	}
	events := listEvents(t, c, ep)
	if len(events) != 1 {
		t.Fatalf("events %d", len(events))
	}
	text := string(events[0].Payload)
	if strings.Contains(text, secret) || strings.Contains(text, "hunter2secret") {
		t.Fatalf("secret stored: %s", text)
	}
	if !strings.Contains(text, "token count is 4096") || !strings.Contains(text, "password policy") ||
		!strings.Contains(text, "/src/main.go") || !strings.Contains(text, "4242424242424241") {
		t.Fatalf("benign text missing: %s", text)
	}

	var other struct {
		ID string `json:"id"`
	}
	status, rawOther, _ := c.do(http.MethodPost, "/v1/tenants", map[string]any{"name": "Other"}, "")
	if status != http.StatusCreated {
		t.Fatalf("other %d %s", status, rawOther)
	}
	if err := json.Unmarshal(rawOther, &other); err != nil {
		t.Fatal(err)
	}
	status, bodyOther, _ := c.do(http.MethodGet, "/v1/tenants/"+other.ID+"/endpoints/"+ep+"/events", nil, other.ID)
	if status != http.StatusNotFound {
		t.Fatalf("cross-tenant events %d %s", status, bodyOther)
	}
	status, bodyOther, _ = c.do(http.MethodGet, "/v1/tenants/"+other.ID+"/kills", nil, other.ID)
	if status != http.StatusOK {
		t.Fatalf("other kills %d %s", status, bodyOther)
	}
	var kills []control.Command
	if err := json.Unmarshal(bodyOther, &kills); err != nil {
		t.Fatal(err)
	}
	if len(kills) != 0 {
		t.Fatalf("other tenant sees kills %+v", kills)
	}
}

type auditRow struct {
	Action  string `json:"action"`
	Target  string `json:"target"`
	Payload []byte `json:"payload"`
}

func enroll(t *testing.T, c *client, host string) string {
	t.Helper()
	var ep struct {
		ID string `json:"id"`
	}
	raw := c.must(http.MethodPost, "/v1/tenants/"+c.tenant+"/endpoints", map[string]any{
		"hostname": host, "os": "linux", "endpoint_version": "0.5.0",
	})
	if err := json.Unmarshal(raw, &ep); err != nil {
		t.Fatal(err)
	}
	return ep.ID
}

func openSession(t *testing.T, c *client, endpoint, family string) control.Session {
	t.Helper()
	var sess control.Session
	raw := c.must(http.MethodPost, "/v1/tenants/"+c.tenant+"/endpoints/"+endpoint+"/sessions", map[string]string{"family": family})
	if err := json.Unmarshal(raw, &sess); err != nil {
		t.Fatal(err)
	}
	return sess
}

func engage(t *testing.T, c *client, scope, scopeID, reason string) control.Command {
	t.Helper()
	var cmd control.Command
	raw := c.must(http.MethodPost, "/v1/tenants/"+c.tenant+"/kills", map[string]string{
		"scope": scope, "scope_id": scopeID, "reason": reason,
	})
	if err := json.Unmarshal(raw, &cmd); err != nil {
		t.Fatal(err)
	}
	return cmd
}

func release(t *testing.T, c *client, id string) {
	t.Helper()
	c.must(http.MethodPost, "/v1/tenants/"+c.tenant+"/kills/"+id+"/release", map[string]any{})
}

func ack(t *testing.T, c *client, endpoint, commandID string, ids []string) {
	t.Helper()
	if ids == nil {
		ids = []string{}
	}
	c.must(http.MethodPost, "/v1/tenants/"+c.tenant+"/endpoints/"+endpoint+"/kill-acks", map[string]any{
		"command_id": commandID, "stopped_session_ids": ids, "stopped_at": time.Now().UTC(),
	})
}

func controlView(t *testing.T, c *client, endpoint string, waitMS int) control.View {
	t.Helper()
	var view control.View
	raw := c.must(http.MethodGet, "/v1/tenants/"+c.tenant+"/endpoints/"+endpoint+"/control?wait_ms="+itoa(waitMS), nil)
	if err := json.Unmarshal(raw, &view); err != nil {
		t.Fatal(err)
	}
	return view
}

func sessionByID(t *testing.T, c *client, endpoint, id string) control.Session {
	t.Helper()
	var sessions []control.Session
	raw := c.must(http.MethodGet, "/v1/tenants/"+c.tenant+"/endpoints/"+endpoint+"/sessions", nil)
	if err := json.Unmarshal(raw, &sessions); err != nil {
		t.Fatal(err)
	}
	for _, s := range sessions {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("session %s not found", id)
	return control.Session{}
}

func listEvents(t *testing.T, c *client, endpoint string) []control.Event {
	t.Helper()
	var events []control.Event
	raw := c.must(http.MethodGet, "/v1/tenants/"+c.tenant+"/endpoints/"+endpoint+"/events", nil)
	if err := json.Unmarshal(raw, &events); err != nil {
		t.Fatal(err)
	}
	return events
}

func listAudit(t *testing.T, c *client, action string) []auditRow {
	t.Helper()
	path := "/v1/tenants/" + c.tenant + "/audit?limit=1000"
	if action != "" {
		path += "&action=" + action
	}
	var entries []auditRow
	raw := c.must(http.MethodGet, path, nil)
	if err := json.Unmarshal(raw, &entries); err != nil {
		t.Fatal(err)
	}
	return entries
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [16]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
