//go:build integration

package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/yansigit/agent-governance/contracts/control"
	"github.com/yansigit/agent-governance/contracts/registry"
	"github.com/yansigit/agent-governance/services/store"
)

func TestKillAndEventsStayInsideTenant(t *testing.T) {
	reset(t)
	ctx := context.Background()
	at := time.Unix(1_700_000_000, 0).UTC()
	a, err := db.CreateTenant(ctx, "ada", "Alpha", "team", 30, at)
	if err != nil {
		t.Fatal(err)
	}
	b, err := db.CreateTenant(ctx, "bea", "Beta", "oss", 30, at)
	if err != nil {
		t.Fatal(err)
	}
	ep, err := db.EnrollEndpoint(ctx, a.ID, "ada", registry.NewEndpoint{
		Hostname: "ada", OS: "linux", EndpointVersion: "0.5.0",
	}, at)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := db.OpenSession(ctx, a.ID, "ada", ep.ID, "claude-code", at)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.EngageKill(ctx, a.ID, "ada", control.ScopeSession, sess.ID, "once", at); err != nil {
		t.Fatal(err)
	}
	if _, err := db.IngestEvents(ctx, a.ID, ep.ID, []control.Event{{
		ID: "22222222-2222-4222-8222-222222222222", Kind: control.EventToolCall,
		Payload: []byte(`{"args":"token count is 4096"}`), OccurredAt: at,
	}}, at); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"kill_switches", "kill_deliveries", "harness_sessions", "session_events"} {
		n, err := db.CountVisible(ctx, b.ID, table)
		if err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("tenant B sees %d %s rows", n, table)
		}
		n, err = db.CountVisible(ctx, a.ID, table)
		if err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Fatalf("tenant A sees %d %s rows", n, table)
		}
	}
	if _, err := db.GetEndpoint(ctx, b.ID, ep.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross get = %v", err)
	}
	if _, err := db.OpenSession(ctx, b.ID, "bea", ep.ID, "codex", at); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross open = %v", err)
	}
	if err := db.VerifyAudit(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
}

func TestTeamKillStopsOnlyThatTeam(t *testing.T) {
	reset(t)
	ctx := context.Background()
	at := time.Unix(1_700_000_100, 0).UTC()
	a, err := db.CreateTenant(ctx, "ada", "Alpha", "team", 30, at)
	if err != nil {
		t.Fatal(err)
	}
	platform, err := db.EnrollEndpoint(ctx, a.ID, "ada", registry.NewEndpoint{
		Hostname: "platform-1", OS: "linux", EndpointVersion: "0.5.0", TeamID: "platform",
	}, at)
	if err != nil {
		t.Fatal(err)
	}
	research, err := db.EnrollEndpoint(ctx, a.ID, "ada", registry.NewEndpoint{
		Hostname: "research-1", OS: "linux", EndpointVersion: "0.5.0", TeamID: "research",
	}, at)
	if err != nil {
		t.Fatal(err)
	}
	platSess, err := db.OpenSession(ctx, a.ID, "ada", platform.ID, "claude-code", at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.OpenSession(ctx, a.ID, "ada", research.ID, "codex", at); err != nil {
		t.Fatal(err)
	}
	cmd, targets, err := db.EngageKill(ctx, a.ID, "ada", control.ScopeTeam, "platform", "stop the team", at)
	if err != nil {
		t.Fatal(err)
	}
	if !cmd.Created || cmd.Scope != control.ScopeTeam || len(targets) != 1 || targets[0] != platform.ID {
		t.Fatalf("cmd %+v targets %v", cmd, targets)
	}
	view, err := db.ControlView(ctx, a.ID, platform.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Blocks) != 1 || view.Blocks[0].Scope != control.ScopeTeam {
		t.Fatalf("platform view %+v", view)
	}
	other, err := db.ControlView(ctx, a.ID, research.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(other.Blocks) != 0 || len(other.Commands) != 0 {
		t.Fatalf("research view %+v", other)
	}
	ack, err := db.AckKill(ctx, a.ID, "ada", platform.ID, cmd.ID, []string{platSess.ID}, at, at)
	if err != nil {
		t.Fatal(err)
	}
	if len(ack.StoppedSessionIDs) != 1 || ack.StoppedSessionIDs[0] != platSess.ID {
		t.Fatalf("ack %+v", ack)
	}
	sessions, err := db.ListSessions(ctx, a.ID, research.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 || sessions[0].State != control.StateRunning {
		t.Fatalf("research sessions %+v", sessions)
	}
	released, _, err := db.ReleaseKill(ctx, a.ID, "ada", cmd.ID, at.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if released.ReleasedAt == nil {
		t.Fatal("team kill was not released")
	}
	cleared, err := db.ControlView(ctx, a.ID, platform.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(cleared.Blocks) != 0 {
		t.Fatalf("after release %+v", cleared)
	}
}
