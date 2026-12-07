// Package testrig runs the live-agent rig and the scaffold contract tests.
//
// The rig installs or detects Claude Code, OpenCode, Codex, the Grok Build
// TUI, and Antigravity, enrols an endpoint, and records one result per
// harness. Gemini CLI is not a harness. Credentials come from the
// environment or a mode-0600 file. A check that needs a model call is
// SKIPPED-NO-CREDENTIALS when those are absent, and is not recorded as a pass.
package testrig
