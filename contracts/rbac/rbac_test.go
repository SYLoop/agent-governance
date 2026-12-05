package rbac_test

import (
	"reflect"
	"testing"

	"github.com/yansigit/agent-governance/contracts/rbac"
)

func TestAllRoles(t *testing.T) {
	want := []rbac.Role{rbac.Admin, rbac.Approver, rbac.Viewer, rbac.Auditor}
	got := rbac.All()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("All() = %#v, want %#v", got, want)
	}
	strings := []string{"admin", "approver", "viewer", "auditor"}
	for i, role := range got {
		if string(role) != strings[i] {
			t.Fatalf("role %d = %q, want %q", i, role, strings[i])
		}
	}
}

func TestParse(t *testing.T) {
	cases := []struct {
		in   string
		ok   bool
		want rbac.Role
	}{
		{in: "admin", ok: true, want: rbac.Admin},
		{in: "approver", ok: true, want: rbac.Approver},
		{in: "viewer", ok: true, want: rbac.Viewer},
		{in: "auditor", ok: true, want: rbac.Auditor},
		{in: "Admin", ok: false},
		{in: "owner", ok: false},
		{in: "editor", ok: false},
		{in: "superuser", ok: false},
		{in: "", ok: false},
	}
	for _, tc := range cases {
		name := tc.in
		if name == "" {
			name = "empty"
		}
		t.Run(name, func(t *testing.T) {
			got, ok := rbac.Parse(tc.in)
			if ok != tc.ok {
				t.Fatalf("Parse(%q) ok = %v, want %v", name, ok, tc.ok)
			}
			if got != tc.want {
				t.Fatalf("Parse(%q) = %q, want %q", name, got, tc.want)
			}
		})
	}
}
