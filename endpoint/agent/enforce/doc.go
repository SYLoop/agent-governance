// Package enforce is the endpoint pre-execution gate.
//
// A harness hook runs the governance-hook binary before a tool call. The
// binary classifies the call, evaluates the versioned policy document with
// services/policy, and only then returns allow or deny. It does not execute
// the tool command. Approval holds pause inside the hook until an approver
// writes a decision or the timeout elapses, and a timeout denies.
//
// When GOVERNANCE_KILL_FILE is set, the hook reads the endpoint agent's
// kill-block.json before policy. A tenant or endpoint block denies every
// call. A session id in that file denies that session. A missing file denies
// the call. The console's in-memory kill switch is a different control and
// is not consulted here.
//
// Budget caps are not computed here. When a spend endpoint is configured,
// the hook calls the decision API from WP0.5 component 6
// (services/spend.Service.Decide, POST /v1/decisions) and treats hold as an
// approval hold. allow and warn do not override a policy deny.
//
// Harness mechanisms, checked against each product's hook docs:
//
//   - Claude Code: command hook on PreToolUse. Stdin is the tool-call JSON.
//     Stdout is hookSpecificOutput.permissionDecision allow or deny. Exit 0.
//     The install fragment sets onFailure to block because a crashed hook
//     otherwise fails open.
//   - OpenCode: a plugin, not a settings command hook. v1 registers
//     tool.execute.before and throws to stop the call. v2 registers
//     ctx.tool.hook("execute.before") and throws the same way. The shipped
//     plugin (opencode/plugin.mjs) does both and delegates the decision to
//     this binary. OpenCode's host is not started here.
//   - Codex: command hook on PreToolUse, same stdin shape and the same
//     hookSpecificOutput deny as Claude Code. Codex still fail-opens when a
//     PreToolUse hook crashes, times out, or returns permissionDecision ask.
//     This hook never returns ask; it waits, then returns allow or deny.
//   - Grok Build TUI, including legacy Cursor: one family (grok). The TUI
//     reads PreToolUse command hooks and also Cursor's beforeShellExecution,
//     beforeReadFile, and beforeMCPExecution events. Cursor's schema is
//     permission allow or deny. The TUI accepts hookSpecificOutput.
//     failClosed is set because a crashed hook otherwise fails open.
//   - Antigravity (agy): PreToolUse command hook. Stdin carries toolCall.
//     Stdout is decision allow or deny. A crashed hook's failure mode is the
//     harness's, and this package does not claim it fails closed.
//
// Live sessions against the real agents are component 10. Tests drive the
// hook with fixture payloads.
package enforce
