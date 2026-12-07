package access_test

import (
	"testing"

	"github.com/yansigit/agent-governance/console/access"
	"github.com/yansigit/agent-governance/contracts/rbac"
)

// matrix is the product rule for the four console roles.
// A missing cell is a test bug: every role is listed for every permission.
var matrix = map[access.Permission]map[rbac.Role]bool{
	access.InventoryRead: {
		rbac.Admin: true, rbac.Approver: true, rbac.Viewer: true, rbac.Auditor: true,
	},
	access.MCPRead: {
		rbac.Admin: true, rbac.Approver: true, rbac.Viewer: true, rbac.Auditor: true,
	},
	access.MCPWrite: {
		rbac.Admin: true, rbac.Approver: false, rbac.Viewer: false, rbac.Auditor: false,
	},
	access.PolicyRead: {
		rbac.Admin: true, rbac.Approver: true, rbac.Viewer: true, rbac.Auditor: true,
	},
	access.PolicyWrite: {
		rbac.Admin: true, rbac.Approver: false, rbac.Viewer: false, rbac.Auditor: false,
	},
	access.ApprovalRead: {
		rbac.Admin: true, rbac.Approver: true, rbac.Viewer: true, rbac.Auditor: true,
	},
	access.ApprovalDecide: {
		rbac.Admin: false, rbac.Approver: true, rbac.Viewer: false, rbac.Auditor: false,
	},
	access.AuditRead: {
		rbac.Admin: true, rbac.Approver: false, rbac.Viewer: false, rbac.Auditor: true,
	},
	access.AuditVerify: {
		rbac.Admin: true, rbac.Approver: false, rbac.Viewer: false, rbac.Auditor: true,
	},
	access.AuditExport: {
		rbac.Admin: true, rbac.Approver: false, rbac.Viewer: false, rbac.Auditor: true,
	},
	access.SpendRead: {
		rbac.Admin: true, rbac.Approver: true, rbac.Viewer: true, rbac.Auditor: true,
	},
	access.SpendWrite: {
		rbac.Admin: true, rbac.Approver: false, rbac.Viewer: false, rbac.Auditor: false,
	},
	access.KillRead: {
		rbac.Admin: true, rbac.Approver: true, rbac.Viewer: true, rbac.Auditor: true,
	},
	access.KillWrite: {
		rbac.Admin: true, rbac.Approver: false, rbac.Viewer: false, rbac.Auditor: false,
	},
	access.AccountWrite: {
		rbac.Admin: true, rbac.Approver: false, rbac.Viewer: false, rbac.Auditor: false,
	},
}

func TestEveryRolePermissionPair(t *testing.T) {
	perms := access.All()
	if len(perms) != len(matrix) {
		t.Fatalf("All() has %d permissions, matrix has %d", len(perms), len(matrix))
	}
	seen := map[access.Permission]bool{}
	for _, p := range perms {
		if seen[p] {
			t.Fatalf("duplicate permission %s", p)
		}
		seen[p] = true
		row, ok := matrix[p]
		if !ok {
			t.Fatalf("matrix missing %s", p)
		}
		if len(row) != len(rbac.All()) {
			t.Fatalf("%s matrix has %d roles, want %d", p, len(row), len(rbac.All()))
		}
		for _, role := range rbac.All() {
			want, ok := row[role]
			if !ok {
				t.Fatalf("%s missing role %s", p, role)
			}
			got := access.Allows(role, p)
			if got != want {
				t.Fatalf("Allows(%s, %s) = %v, want %v", role, p, got, want)
			}
		}
	}
}

func TestUnknownRoleAndPermissionDenied(t *testing.T) {
	if access.Allows(rbac.Role("owner"), access.PolicyRead) {
		t.Fatal("unknown role was allowed")
	}
	if access.Allows(rbac.Admin, access.Permission("policy.delete")) {
		t.Fatal("unknown permission was allowed")
	}
	if access.Allows("", access.InventoryRead) {
		t.Fatal("empty role was allowed")
	}
}
