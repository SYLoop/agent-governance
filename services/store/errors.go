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
	// ErrTokenInvalid means the enrolment secret is not a token this control plane issued.
	ErrTokenInvalid = errors.New("enrolment token invalid")
	// ErrTokenUsed means the one-time enrolment token was already consumed.
	ErrTokenUsed = errors.New("enrolment token already used")
	// ErrTokenExpired means the enrolment token's expiry is at or before now.
	ErrTokenExpired = errors.New("enrolment token expired")
	// ErrCertRevoked means the endpoint client certificate serial is revoked.
	ErrCertRevoked = errors.New("certificate revoked")
	// ErrCertExpired means the endpoint client certificate is outside its validity window.
	ErrCertExpired = errors.New("certificate expired")
)
