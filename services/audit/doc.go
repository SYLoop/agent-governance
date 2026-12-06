// Package audit is the hash-chained audit log.
// Seal, Verify, and the JSONL/CSV exporters are pure. PostgreSQL persistence
// lives in services/store and rejects updates to the chain.
package audit

// Name is the stable service id for later image and deploy names.
const Name = "audit"
