package spend

import "errors"

// Sentinel errors for callers and the HTTP adapter.
var (
	ErrNotFound   = errors.New("spend: not found")
	ErrConflict   = errors.New("spend: idempotency conflict")
	ErrUnpriced   = errors.New("spend: model has no price")
	ErrValidation = errors.New("spend: validation")
	errNilAudit   = errors.New("spend: audit writer is nil")
)
