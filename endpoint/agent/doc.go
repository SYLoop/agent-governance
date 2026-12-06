// Package agent is the endpoint agent module. Inventory lives in the
// inventory subpackage. The runtime polls the control plane for kill
// commands and streams redacted events. Hooks land in a later WP0.5 component.
package agent

// Name is the endpoint agent binary id.
const Name = "endpoint-agent"
