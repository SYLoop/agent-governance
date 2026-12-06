package accounts

import "context"

// Account is a console login. Role is a contracts/rbac name.
// The password hash is not part of this struct.
type Account struct {
	ID         string
	TenantID   string
	Email      string
	Role       string
	IDPSubject string
}

// Store creates and authenticates local accounts.
type Store interface {
	Create(ctx context.Context, tenantID, email, role, password, idpSubject string) (Account, error)
	Authenticate(ctx context.Context, email, password string) (Account, error)
}
