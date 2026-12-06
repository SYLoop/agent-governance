// Package policy evaluates versioned policy documents.
// Persistence, push, and the HTTP API live in services/store and services/api.
// Budget rules are carried on the document and are not evaluated here.
package policy

// Name is the stable service id for later image and deploy names.
const Name = "policy"
