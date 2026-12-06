// Package spend is the contract between the control plane and the spend ledger.
//
// Recorder and Reader are the interfaces the control plane defined. Event is
// one usage report from an endpoint. Status is a point-in-time cap reading
// (ok, warn, hold). This package does not price tokens or open a database.
//
// UsageEvent and Decision are the vocabulary the spend service and a later
// enforcement component share. Allow is under the warning line, warn does not
// block, and hold waits for an override. Prompt text and file contents are
// not part of a usage event.
package spend
