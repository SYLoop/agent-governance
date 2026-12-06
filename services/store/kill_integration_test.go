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
