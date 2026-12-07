package access

import "github.com/yansigit/agent-governance/contracts/rbac"

// Permission is one console action enforced on the server.
type Permission string

const (
	InventoryRead  Permission = "inventory.read"
	MCPRead        Permission = "mcp.read"
	MCPWrite       Permission = "mcp.write"
	PolicyRead     Permission = "policy.read"
	PolicyWrite    Permission = "policy.write"
	ApprovalRead   Permission = "approval.read"
	ApprovalDecide Permission = "approval.decide"
	AuditRead      Permission = "audit.read"
	AuditVerify    Permission = "audit.verify"
	AuditExport    Permission = "audit.export"
	SpendRead      Permission = "spend.read"
	SpendWrite     Permission = "spend.write"
	KillRead       Permission = "killswitch.read"
	KillWrite      Permission = "killswitch.write"
	AccountWrite   Permission = "account.write"
)

// All returns the permissions in stable order.
func All() []Permission {
	return []Permission{
		InventoryRead,
		MCPRead,
		MCPWrite,
		PolicyRead,
		PolicyWrite,
		ApprovalRead,
		ApprovalDecide,
		AuditRead,
		AuditVerify,
		AuditExport,
		SpendRead,
		SpendWrite,
		KillRead,
		KillWrite,
		AccountWrite,
	}
}

// Allows reports whether role may perform p.
// Unknown roles and unknown permissions are denied.
// Admin is not a superuser: only an approver may decide a hold.
// Audit search, chain verification, and export are admin and auditor.
// Approver and viewer do not get the audit log.
func Allows(role rbac.Role, p Permission) bool {
	if _, ok := rbac.Parse(string(role)); !ok {
		return false
	}
	switch p {
	case InventoryRead, MCPRead, PolicyRead, ApprovalRead, SpendRead, KillRead:
		return true
	case MCPWrite, PolicyWrite, SpendWrite, KillWrite, AccountWrite:
		return role == rbac.Admin
	case ApprovalDecide:
		return role == rbac.Approver
	case AuditRead, AuditVerify, AuditExport:
		return role == rbac.Admin || role == rbac.Auditor
	default:
		return false
	}
}
