package store

import "errors"

var (
	// ErrNotFound is a missing row in the caller's tenant. A row that exists
	// in another tenant is also not found.
	ErrNotFound = errors.New("not found")
	// ErrConflict is a unique-constraint collision inside the tenant.
	ErrConflict = errors.New("conflict")
	// ErrInvalid is a rejected request or a role that cannot enforce isolation.
	ErrInvalid = errors.New("invalid")
	// ErrBlocked is a session open rejected by an active kill switch.
	ErrBlocked = errors.New("blocked")
)
