# Threat model: what a hook can and cannot stop

Status: 2026-12-15, for the local-first pack (`docs/plan-local-first.md`). Experimental.

Agent Governance sits inside the coding agent's own extension points (a Claude Code `PreToolUse` hook, an
OpenCode `tool.execute.before` plugin, and the equivalents for Codex and Grok Build). That position decides
what it can promise. The short version: **it is a guardrail against an agent's accidents and an audit trail
of what the agent proposed and who approved it. It is not a security boundary against the developer who
runs the agent, nor against malware on the machine.**

## Actors

| Actor | In scope? | Why |
|---|---|---|
| The agent (model output driving tools) | Yes, primary | The agent proposes tool calls through the harness; every proposal the harness routes through the hook is checked before it runs |
| A prompt-injected agent (hostile repo file, web page, MCP tool output) | Partly | Same path as above: its tool calls are checked. It can still choose commands the classifier does not recognise (see "Classifier limits") |
| A malicious or changed MCP server | Partly | Inventory flags an unknown server and a changed tool list (rug pull). The hook sees the MCP tool call name, not what the server does internally |
| The developer who runs the agent | No | They own the machine and the config files; they can remove the hook. We record the gap, we do not prevent it |
| Malware or another local user with the developer's privileges | No | Can edit the policy, the ledger directory and the harness config |

## What a hook can stop

- A tool call that the harness routes through the hook and that the policy denies: the harness is told
  "deny" with a reason the agent sees, and the command is not run by the harness.
- A call that the policy holds: it waits for a named approval and is denied on timeout.
- A call during a local kill: the hook denies every tool call for a killed session (and all sessions when
  the kill is global) until the kill is cleared.

## What a hook cannot stop

- **Removal or editing of the hook.** The developer (or anything running as them) can delete the hook from
  `~/.claude/settings.json`, remove the OpenCode plugin, or set an environment variable that points the hook
  at another policy.
- **Running the harness without hooks.** For example, a Claude Code flag or managed setting that disables
  hooks, a different config directory, or an older harness build.
- **Commands that do not pass through a hooked tool.** A tool that the hook matcher does not cover, a
  harness that executes a command outside its tool layer, or a script the agent wrote earlier and the
  developer runs later.
- **Indirect effects of an allowed command.** `make deploy` is allowed; what the Makefile does is not seen.
  `bash script.sh` is classified by its text, not by the script's contents.
- **Fail-open harness behaviour.** Some harnesses run the tool when the hook crashes, times out, or returns
  malformed output. Per harness, from the hook fragments in `endpoint/agent/enforce/install.go`:
  - Claude Code: the fragment sets `onFailure: block`.
  - Grok Build and legacy Cursor: the fragment sets `failClosed: true`.
  - Codex: a crashed, timed-out, or malformed hook can fail open.
  - OpenCode: the plugin throws (blocks) when the hook binary fails, but the plugin itself can be removed.
  - Antigravity: detect-only in this plan; no fail-closed claim.
  Claude Code 2.1.347 reads `onFailure` on the hook matcher (seen in its binary; agov writes it there). Fail-open
  behaviour on a crashed hook has not been exercised in a rig run yet. Claude Code 2.1.347 also ships its own
  `rm` guard and refuses some commands (for example a bare `sleep 120`) before any hook runs.

## Classifier limits

The command classifier (`endpoint/agent/enforce/class.go`) is lexical, with one look inside `sh -c` and
`sudo`. It is not a shell parser. Aliases, functions, `eval`, variables (`rm -rf $DIR`), base64-encoded
payloads, and commands written to a file and executed later can hide a destructive command. Those calls are
not labelled, so the policy default applies. A default of `allow` therefore lets them through. This is a
known limitation, not a bug to be fixed with more regular expressions.

## Ledger integrity

- The ledger is a hash chain: each record carries the hash of the previous record. Editing or deleting a
  record in the middle breaks `verify`.
- **It is tamper-evident, not tamper-proof.** Anyone who can write the ledger file can truncate the end of
  the chain, or rewrite the whole chain from the first record with valid hashes. Without an external anchor
  (a hash published somewhere the developer cannot change, such as the team server in Phase 2) a rewritten
  chain cannot be told apart from an honest one.
- Arguments are redacted (secret patterns) before they are written. Redaction is pattern-based; a secret in an
  unknown format can still reach the ledger. Prompt text and file contents are not recorded.

## What is detected (bypass detection)

The pack records, rather than prevents, the bypasses it can see. **Status:** each row says whether it is built; the README status table is the source of truth.

| Signal | How it is seen | Limit | Built |
|---|---|---|---|
| Hook removed from a harness config | `agov status` / the next `agov` command compares the installed hook entries with what `agov install` wrote, and records a gap | Only when `agov` runs again; a developer who also removes `agov` leaves no record locally | yes (`agov status`, every SessionStart); rig-checked for Claude Code and OpenCode |
| Session with no ledger entries | A harness session seen in the harness's own session data with tool activity but no ledger record | Depends on the harness keeping session data the pack can read | Claude Code transcripts only (tests); OpenCode not read |
| Ledger chain break or truncation | `agov verify` fails on a broken link; a sequence number lower than the last one recorded in the state file is flagged | A full rewrite with fresh hashes is not detectable locally (see above) | yes (tests) |
| Changed MCP tool list | Inventory compares the tool-list hash with the first sighting | Only for tool lists the pack can read | yes, in `endpoint/agent/inventory` (fixture tests only) |

## What a security reviewer should take away

Use it to answer "what did the agent try to do, what was blocked, and who approved the risky calls" for
developers who keep it installed. Do not use it as evidence that an agent *could not* have done something.
