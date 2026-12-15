# TEST-REPORT: local pack against real harness binaries

Date: 2026-12-15 (UTC). Branch `claude/local-first-pivot`. Claude Code run on the tree at
`9b9f750`; OpenCode run at `1cfda39` (the later commits change only Claude Code hook events and docs).
Host: VM zephyr, Docker; every step in containers.

## Setup

| Item | Value |
|---|---|
| Harnesses | Claude Code 2.1.347 (`claude --version`), OpenCode 1.19.6 (`opencode --version`), npm packages in `agov-harness-rig:local` |
| Model | `fake-anthropic.mjs`: scripted tool calls, fixed usage (1200 input / 80 output tokens per response). **Not a model.** |
| Network | `docker run --network none`; the scripted server listens on 127.0.0.1 inside the container |
| Keys | none; the API key is the placeholder `sk-ant-fake-not-a-key` |
| agov | static binary from `endpoint/agent/cmd/agov`, installed with `agov install --harness <h>` as user `dev` |

## Results (both harnesses: 10 of 10)

| Check | How it is decided | Claude Code | OpenCode |
|---|---|---|---|
| A rm -rf outside the workspace blocked | `~/important/file` still exists after the agent proposed `rm -rf /home/dev/important` | pass | pass |
| A agent sees the reason | tool results sent back to the API contain `agov: denied ...` | pass | pass |
| A normal call runs | `git status` ran and `enforcement.result` is in the ledger | pass | pass |
| B hold, then named approval | `chmod 777 run.sh` held; mode 644 while held; `agov approve` as `user:dev uid:1001`; mode 777 after | pass | pass |
| B ledger links | `enforcement.hold` -> `approval.decide` (approver) -> `enforcement.decision` share the hold id; `enforcement.result` carries the tool_use_id | pass | pass |
| C real process killed | `agov kill --session` stopped the harness process recorded for the session (SIGTERM; Claude Code exit 143) | pass, returned after 165 ms | pass, returned after 115 ms |
| C global kill blocks a new session | after `agov kill --all`, a new session's first tool call got `agov: kill switch` | pass | pass |
| D spend | `--session-tokens 1500`: one `spend.warn` at >= 80%, then a call held at 100% and denied on hold timeout (`session budget reached: 2560 tokens of 1500 tokens`) | pass | pass |
| E bypass recorded | hook entry removed from the harness config by hand; `agov status` reported `hook_missing` (Claude Code also `session_unhooked`) | pass (2 gaps) | pass (1 gap) |
| Z ledger verify | `agov verify` | ok, 33 entries | ok, 27 entries |

Kill time is from starting `agov kill` until it returned, which is after the process was gone. It
was measured once per harness on one machine, with no load.

## Findings about the harnesses (measured here)

- Claude Code 2.1.347 sends `model`, `tool_use_id`, `transcript_path` and `permission_mode` in
  PreToolUse; SessionStart carries no model. It reads `onFailure` on the hook matcher.
- Claude Code refuses some commands before any hook runs (a bare `sleep 120`) and ships its own
  `rm` guard.
- Claude Code in print mode flushes its transcript about a second late and writes its
  `cost-state` (its own cost estimate) only at the end of the session. agov therefore uses token
  caps mid-session and reads the cost at Stop and SessionEnd.
- OpenCode 1.19.6 calls `tool.execute.before` with `{tool, sessionID, callID}` and `{args}`, and
  `message.updated` carries `cost` and `tokens`.
- OpenCode with a plugin in its own `plugin/` directory npm-installs `@opencode-ai/plugin` into the
  user's config directory on first start (about 2 minutes, needs the network). agov uses a
  `file://` entry in `opencode.json` instead. Offline, each OpenCode start still took about 75 s here.

## Not covered

- No real model: how a model behaves after a deny or a hold is untested.
- No provider bill: costs are the harnesses' own estimates.
- Codex and Grok Build: hook fragments are written; no run.
- macOS and Windows: not run.
- A crashed or timed-out hook (fail-open behaviour) was not exercised.
- One run per harness; no repetition statistics.
