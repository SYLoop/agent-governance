package runtime

import "errors"

var (
	// ErrBlocked means a kill switch is stopping new sessions.
	ErrBlocked = errors.New("blocked")
	// ErrUnavailable means the control plane could not be reached.
	ErrUnavailable = errors.New("control plane unavailable")
	// ErrNotFound means the session is not running on this agent.
	ErrNotFound = errors.New("not found")
	// ErrInvalid means the local request was rejected.
	ErrInvalid = errors.New("invalid")
)
