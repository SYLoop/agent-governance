package messaging

import "testing"

func TestSubjectUsesKindAndGroup(t *testing.T) {
	event := Event{ID: "e1", Kind: KindKill, TenantID: "tenant-a", Group: "scope-1"}
	got, err := event.Subject("agent-governance")
	if err != nil {
		t.Fatal(err)
	}
	if got != "agent-governance.kill.scope-1" {
		t.Fatalf("subject = %s", got)
	}
}

func TestSubjectDefaultsGroupToTenant(t *testing.T) {
	event := Event{ID: "e1", Kind: KindAudit, TenantID: "tenant-a"}
	got, err := event.Subject("agent-governance")
	if err != nil {
		t.Fatal(err)
	}
	if got != "agent-governance.audit.tenant-a" {
		t.Fatalf("subject = %s", got)
	}
}

func TestSubjectRejectsMissingID(t *testing.T) {
	_, err := (Event{Kind: KindAlert, Group: "g"}).Subject("agent-governance")
	if err == nil {
		t.Fatal("expected an error for an empty id")
	}
}
