// Package agent is the endpoint agent module. Inventory lives in the
// inventory subpackage. Pre-execution hooks live in the enforce subpackage
// and the governance-hook binary. The runtime polls the control plane for
// kill commands and streams redacted events.
package agent

// Name is the endpoint agent binary id.
const Name = "endpoint-agent"
