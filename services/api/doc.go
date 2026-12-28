// Package api is the control-plane HTTP API for the registry, policy
// evaluation, MCP and model decisions, policy push, the audit log,
// enrolment tokens, the kill switch, redacted session events, and, when
// the process mounts it, the spend ledger (PostgreSQL when the control plane
// has a database, with an in-memory fallback for tests).
package api

// Name is the stable service id for later image and deploy names.
const Name = "api"
