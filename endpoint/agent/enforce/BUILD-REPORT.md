# BUILD-REPORT

Package: `endpoint/agent/enforce` and `endpoint/agent/cmd/hook`
Component: WP0.5 component 4 — pre-execution enforcement
Date: 2026-12-06
Commit: `0dd490b86e90243aac246f196091d56dd3a57883` on `wp05-enforcement`.

## What was built

A pre-execution gate on the endpoint. Harness hooks call `governance-hook` (`endpoint/agent/cmd/hook`). The binary reads one tool-call payload on stdin, classifies it, evaluates the versioned policy document with `services/policy.Evaluate`, and writes allow or deny on stdout. It does not run the tool command.

Command classes, matched lexically (one extra look inside `sudo`/`doas` and `sh -c`):

| Class | Examples the classifier labels |
|---|---|
| `destructive-shell` | `rm -r`/`-rf`, `Remove-Item -Recurse`, `git clean -fd`, `find -delete`, `shred`, `mkfs`, `dd of=` |
| `terraform-destroy` | `terraform`/`tofu`/`terragrunt destroy` |
| `production-db` | `dropdb`, `drop table`/`drop database` via psql/mysql/mariadb/mongosh, `redis-cli flushall`, a DB CLI aimed at a `prod.`/`production` host |
| `force-push` | `git push --force`, `-f`, `--force-with-lease` |
| `secret-read` | read/cat of `.env`, private keys, `.pem`, `.aws/credentials`, `.ssh`, `secrets/` |
| `secret-exfil` | a secret path in the same command as curl/wget/nc/ssh or a web tool |
| `network-egress` | curl, wget, nc, ssh, scp, WebFetch |
| `privileged-ops` | sudo, chmod 777, chown, `kubectl delete`, `docker --privileged` |

The policy document decides allow, deny, or hold. An empty class follows the document default (the engine's default is deny when the document leaves it unset). A hold pauses inside the hook until `governance-hook decide` writes an approver decision, or until `GOVERNANCE_HOLD_TIMEOUT` (default 2m). Timeout denies. The harness is not returned `ask`: Codex fail-opens on `permissionDecision: ask`, and a local prompt would skip the team approver.

Every hold and final decision is appended to a local JSONL chain sealed with `services/audit.Seal`, the same hash as the control-plane log. The payload is one record of proposal, policy version, decision, and result. Command text is redacted and truncated before it is stored.

Budget caps are not computed here. `BudgetDecider` matches component 6's `Decide` result (`allow`, `warn`, `hold` on `POST /v1/decisions`). `HTTPBudget` is that client. `hold` becomes an approval hold when policy would allow. `warn` is recorded and does not override a policy deny. A budget error or an unknown action denies. `contracts/spend` on main was not edited: that file is the control-plane stub (`Reader.Status` with `ok`/`warn`/`hold`), and component 6's types are still on PR #2.

Harness mechanisms the install fragments describe:

| Family | Mechanism | Decision stdout | Failure note |
|---|---|---|---|
| `claude-code` | `PreToolUse` command hook in `.claude/settings.json` | `hookSpecificOutput.permissionDecision` allow or deny, exit 0 | Fragment sets `onFailure: block`. A crashed hook otherwise fails open. |
| `opencode` | Plugin `endpoint/agent/enforce/opencode/plugin.mjs`. v1 `tool.execute.before` throws. v2 `ctx.tool.hook("execute.before")` throws. Both call the binary. | The plugin reads `permissionDecision`. | No settings command hook. OpenCode itself is not started by this package. |
| `codex` | `PreToolUse` command hook in `.codex/hooks.json` | Same `hookSpecificOutput` shape as Claude Code. No extra fields. | Codex can fail open on crash, timeout, or malformed output. There is no `failClosed` field in the hook schema this package targeted. The hook does not return `ask`. |
| `grok` (TUI) | `PreToolUse` command hook in `.grok/hooks/governance.json` | Same `hookSpecificOutput` shape. Grok treats `permissionDecision` as canonical. | Fragment sets `failClosed: true`. |
| `grok` (legacy Cursor) | `.cursor/hooks.json` `beforeShellExecution`, `beforeReadFile`, `beforeMCPExecution` | `permission` allow or deny | Same binary. Fragment sets `failClosed: true`. Invalid Cursor JSON fail-closes, so the allow response is only the Cursor fields. |
| `agy` | `PreToolUse` command hook in `.agents/hooks.json` | `decision` allow or deny | A crashed agy hook's failure mode is not claimed here. |

`InstallFragments` returns those documents. It does not write them into a home directory. `policy.example.json` is an example snapshot (deny the destructive and secret classes, hold network and privileged). It is not loaded unless `GOVERNANCE_POLICY` points at it.

## Commands

Working directory: `/agent/repos/agent-governance`. Go 1.27.0. golangci-lint 2.15.0.

```sh
make fmt-check
make lint
make test
```

Enforcement package, including the race detector:

```sh
cd endpoint/agent && go test ./enforce/ -count=1 -race
```

## Test results

`make fmt-check` printed nothing and exited 0. `make lint` reported `0 issues` in every module. `make test` passed in every module. `go test ./enforce/ -count=1 -race` passed: 22 tests, 52 subtests, 74 pass events, 0 fail, 0 skip.

Detail is in `endpoint/agent/enforce/TEST-REPORT.md`.

## Evidence

- Binary: `endpoint/agent/cmd/hook`
- Gate: `endpoint/agent/enforce`
- OpenCode plugin: `endpoint/agent/enforce/opencode/plugin.mjs`
- Example policy: `endpoint/agent/enforce/policy.example.json`
- Local test log: `make test` and `go test ./enforce/ -count=1 -race` on 2026-12-06, Go 1.27.0
- GitHub Actions run `47619759370` on pull request #6, event `pull_request`, head `0209fe6a4e7898c7f046d49c3c7e79a43d542e3c`: conclusion `success`. https://github.com/yansigit/agent-governance/actions/runs/47619759370
  - `format` success, https://github.com/yansigit/agent-governance/actions/runs/47619759370/job/145987949096
  - `lint` success, https://github.com/yansigit/agent-governance/actions/runs/47619759370/job/145987949000
  - `unit-tests` success, https://github.com/yansigit/agent-governance/actions/runs/47619759370/job/145987948836
  - `integration-tests` success, https://github.com/yansigit/agent-governance/actions/runs/47619759370/job/145987948993
  - `ci-gate` success, https://github.com/yansigit/agent-governance/actions/runs/47619759370/job/145988344892
- GitGuardian Security Checks on the same commit succeeded and reported no secrets: https://github.com/yansigit/agent-governance/runs/145987945573
- The `release` workflow was not triggered. This run is CI for the report commit that sits on the implementation commit `0dd490b`. The docs commit that records these URLs does not, by itself, re-prove the Go tests.

## Honest negatives

- No live Claude Code, OpenCode, Codex, Grok, Cursor, or Antigravity process ran. Payloads are fixtures. Component 10 is the live check.
- The OpenCode test imports the plugin from Node and calls `tool.execute.before`. It does not boot OpenCode. If `node` is absent the test skips; the binary test still feeds the plugin's payload shape.
- The classifier is not a shell parser. `eval`, base64, aliases, and a second level of quoting can stay unlabeled. The policy default still applies.
- `git push` without a force flag is not `network-egress`.
- Codex and, as far as the agy hook schema states, Antigravity can still run a tool if the hook process is killed before it prints deny. Install snippets set fail-closed only where the harness documents that switch (Claude `onFailure`, Grok/Cursor `failClosed`).
- The endpoint chain is a file, not the Postgres `audit_log` table. It uses the same `Seal`/`Verify`. Shipping events to the control plane is the later stream.
- `governance-hook decide` records the approver id it is given. It does not check `contracts/rbac`. That check belongs with the console.
- Holds are files polled every 20ms, not the approvals API.
- Component 6 is not linked in-process. The client speaks its HTTP decision shape. `contracts/spend` on main was left alone so this branch does not fight PR #2 over that package.
- `policy.Action.Harness` is stored on the audit record. The policy matcher does not have a harness field, and this package does not add one.
- Windows file locking is a no-op (`lock_other.go`). The product's first targets are Linux and macOS.
- No performance numbers.

## Out of scope

Kill switch, MCP allowlist enforcement, the console, the installer, event streaming to the control plane, and spend accounting (pricing, ledger, caps). Those are other WP0.5 components. This package only consumes a budget decision.
