// Package policy evaluates versioned policy documents.
// Persistence, push, and the HTTP API live in services/store and services/api.
// Budget rules are carried on the document and are not evaluated here.
//
// Evaluate decides a tool call. EvaluateMCP decides configured MCP servers
// against an allowlist and inventory toolset_change findings. EvaluateModels
// decides model ids and providers for a harness. An absent mcp or models
// section is not an allow: the result is unset and configured is false.
package policy

// Name is the stable service id for later image and deploy names.
const Name = "policy"
