package accounts

import "errors"

var (
	// ErrUnauthorized is a failed login. Unknown email and a wrong password
	// return this same error.
	ErrUnauthorized = errors.New("unauthorized")
	// ErrConflict is a duplicate email.
	ErrConflict = errors.New("conflict")
	// ErrInvalid is a rejected email, role, or password.
	ErrInvalid = errors.New("invalid")
)
