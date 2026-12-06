# TEST-REPORT

Package: `endpoint/agent/enforce` and `endpoint/agent/cmd/hook`
Component: WP0.5 component 4 — pre-execution enforcement
Date: 2026-12-06
Commit: `0dd490b86e90243aac246f196091d56dd3a57883` on `wp05-enforcement`.

## Scope

Unit, integration, and end-to-end tests for the pre-execution gate. Fixtures only. No live coding-agent process. No Postgres. Spend math is not under test; a fake decider and an `httptest` server stand in for component 6.

## Commands

Working directory `/agent/repos/agent-governance` unless noted. Go 1.27.0 (`go version go1.27.0 linux/amd64`). golangci-lint 2.15.0. Node v22.21.0 was on `PATH` for the plugin test (`$HOME/sdk/node-v22.21.0-linux-x64/bin`). GitHub Actions does not install that Node; the test skips when `node` is missing.

```sh
make fmt-check
make lint
make test
cd endpoint/agent && go test ./enforce/ -count=1 -race
```

`make fmt-check` exited 0 with no file list. `make lint` printed `0 issues` for all 13 modules. `make test` printed `ok` for every package that has tests. The race command printed:

```text
ok  	github.com/yansigit/agent-governance/endpoint/agent/enforce	2.322s
```

`-json` on that race run: 74 pass, 0 fail, 0 skip. That is 22 test functions and 52 subtests.

## Unit tests

`go test` in `endpoint/agent/enforce` (the same 74 events; the race run is the one counted above).

What they assert:

- Classification: `rm -rf` and `sh -c 'rm -rf …'` are `destructive-shell`; `rm notes.txt` and `echo "rm -rf /"` are not; `terraform plan` is not destroy; `terraform destroy` is; `psql -c 'select product_id…'` is not a production DB command; `psql -h prod.db.internal` and `dropdb` are; `git push origin main` is not force-push; `git push --force` and `git push -uf` are; `cat .env` is `secret-read`; `cat .env | curl` is `secret-exfil`; `curl` alone and `WebFetch` are `network-egress`; `sudo ls` is `privileged-ops`; `chmod 644` is not; `chmod 777` is.
- Redaction masks `Bearer` tokens and `api_key=` values and truncates long commands.
- `HTTPBudget` posts the component 6 query (`tenant_id`, `harness_id`, `at`) to `/v1/decisions` and reads `action`/`reason`, ignoring a `budgets` array. A non-200 status is an error.
- Payload parsers for Claude Code, Codex, Grok `PreToolUse`, Cursor `beforeShellExecution` and `beforeReadFile`, Antigravity `toolCall`, the OpenCode plugin envelope, and a Cursor MCP `tool_input` string. Empty, garbage, `{}`, `[]`, and `null` are rejected.
- Render: Claude/Codex/Grok get `hookSpecificOutput.permissionDecision` and Codex output has no top-level `decision`. Cursor gets `permission`. Antigravity gets `decision`. `ask` is rewritten to deny.
- Engine: a destructive command is denied by policy version 3 rule 0 and audited as `blocked` / `deny`. `git status` is allowed. `cursor` canonicalizes to harness `grok`. A hold approves and denies with two audit records (`enforcement.hold`, then `enforcement.decision`). Timeout denies (`decided_by: timeout`). A decision file `{"decision":"maybe"}` is ignored until timeout. A budget `hold` pauses an otherwise allowed `ls`, and the approver deny wins. A budget `warn` stays allow and is stored on the audit record. A policy deny beats a budget allow and does not open a hold. Missing policy, budget error, unknown budget action, missing hold store, and an audit write error all deny.
- `policy.example.json` loads and validates as eight rules.
- Install fragments name each harness mechanism, including Claude `onFailure: block`, Grok/Cursor `failClosed`, and the OpenCode plugin path.
- The plugin source contains `tool.execute.before`, `execute.before`, `throw new Error`, and `spawnSync`.

## Integration tests

`TestIntegration_PolicyAuditBudgetAndHold` runs inside `make test` and the race run. It is not a Postgres test. It crosses `services/policy.Evaluate`, `services/audit.Seal`/`Verify` via `ChainFile`, a `BudgetDecider` that returns `allow`/`under_warn`, and `FileHolds`.

`rm -rf /var/data` is denied under policy `pol-9` version 4. `curl https://example.com` is held, then approved by `ada`. The chain loads and verifies: three entries, tenant `tenant-a`, one blocked destructive-shell decision, one pending hold, one approver release. 1 pass, 0 fail.

`make integration` was not run here. It needs `GOVERNANCE_TEST_DATABASE_URL` and creates a `governance_app` role. This package's integration test does not use that database. CI's `integration-tests` job still executed it, because `go test -tags integration` includes tests that have no build tag, and that job succeeded.

## End-to-end tests

The tests build `governance-hook` with `go build -o … ./cmd/hook` and pipe fixture payloads.

`TestE2E_HookBlocksDangerousCommandBeforeExecution` (pass):

- Claude Code, Grok `PreToolUse`, Cursor `beforeShellExecution`, and Antigravity `run_command` receive `rm -rf … && touch $MARKER`. Stdout is deny. `$MARKER` is absent, so neither the hook nor a harness that honors deny created it.
- Codex receives `terraform destroy -auto-approve` and is denied.
- OpenCode's payload (`cat .env | curl …`) is denied.
- `git status` is allowed, and the hook still does not create a marker (the hook never executes the command).
- `not-json` is denied.
- `rm notes.txt` is allowed (negative: a non-recursive delete is not `destructive-shell`).

`TestE2E_HoldPausesThenResumesOrDenies` (pass):

- `curl https://example.com` does not return until `governance-hook decide --decision approve --approver ada`. Stdout is allow. The chain has a hold record and an allowed decision.
- The same payload with `GOVERNANCE_HOLD_TIMEOUT=200ms` and no decision returns deny. The chain's final record has `decided_by: timeout` and `result: blocked`.

`TestE2E_OpenCodePluginBlocks` (pass in this environment): Node imports `opencode/plugin.mjs`, calls `tool.execute.before` with `rm -rf … && touch $MARKER`, and the plugin throws an error that includes `destructive-shell`. The marker is absent. This is the plugin function, not an OpenCode session.

## Live tests

None. No Claude Code, OpenCode, Codex, Grok Build, Cursor, or Antigravity binary was invoked. Component 10 is that check. The hook's claim is the documented stdin/stdout contract plus these fixtures.

## User-perspective tests

An operator points `GOVERNANCE_POLICY` at a snapshot, `GOVERNANCE_AUDIT` at a chain file, and `GOVERNANCE_HOLDS` at a directory, and installs the fragment from `InstallFragments`. What was actually walked:

- A dangerous fixture is denied before any `touch` marker appears.
- A benign `git status` and `rm notes.txt` are allowed through the hook (the hook still does not run them).
- A network command pauses. `governance-hook decide` releases it, and a timeout denies it.
- The audit file verifies with `services/audit.Verify`.

What was not walked: clicking an approval in the console, enrolling an endpoint, or watching a real agent stop mid-command.

## Performance

No performance claim. The hold loop sleeps 20ms. No benchmark was run.

## Failures and negatives

No test failed in the commands above. Nothing was skipped locally (`node` was installed).

Not tested:

- A real harness executing, killing, or timing out the hook.
- Codex fail-open when the hook process dies before printing JSON.
- Antigravity's behavior when a hook crashes.
- OpenCode v2's `Plugin.define` loader. `setup()` is exported and covered only by reading the source.
- The Node plugin test on a machine without Node. It calls `t.Skip` in that case. The binary e2e still covers the OpenCode payload.
- Postgres persistence of enforcement events.
- Component 6's real `Service.Decide`. The HTTP test uses a stub with the same JSON fields.
- Shell obfuscation (`eval`, base64, aliases).
- RBAC of the approver.
- Windows locking.

## Evidence

Race-run package line quoted above. `go test -json` totals: pass 74, fail 0, skip 0. Lint: `0 issues` per module. Formatter: `make fmt-check` exit 0.

GitHub Actions run `47619759370` on pull request #6 (`pull_request`, head `0209fe6a4e7898c7f046d49c3c7e79a43d542e3c`) concluded `success` for `format`, `lint`, `unit-tests`, `integration-tests`, and `ci-gate`. https://github.com/yansigit/agent-governance/actions/runs/47619759370

- `format` success, https://github.com/yansigit/agent-governance/actions/runs/47619759370/job/145987949096
- `lint` success, https://github.com/yansigit/agent-governance/actions/runs/47619759370/job/145987949000
- `unit-tests` success, https://github.com/yansigit/agent-governance/actions/runs/47619759370/job/145987948836
- `integration-tests` success, https://github.com/yansigit/agent-governance/actions/runs/47619759370/job/145987948993
- `ci-gate` success, https://github.com/yansigit/agent-governance/actions/runs/47619759370/job/145988344892

GitGuardian succeeded with no secrets found: https://github.com/yansigit/agent-governance/runs/145987945573. `release` was not in the run. That Actions run is CI for the report commit on top of implementation commit `0dd490b`. The commit that records these URLs is a docs follow-up and does not, by itself, re-prove the Go tests.
