package rbac

// Role is a console RBAC role. The set is admin, approver, viewer, and auditor.
type Role string

const (
	Admin    Role = "admin"
	Approver Role = "approver"
	Viewer   Role = "viewer"
	Auditor  Role = "auditor"
)

// All returns the console roles in stable order.
func All() []Role {
	return []Role{Admin, Approver, Viewer, Auditor}
}

// Parse returns the role for an exact lowercase name.
func Parse(name string) (Role, bool) {
	for _, role := range All() {
		if string(role) == name {
			return role, true
		}
	}
	return "", false
}
