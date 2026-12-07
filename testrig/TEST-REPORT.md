# TEST-REPORT

Package: `testrig`
Component: WP0.5 component 10 — live-agent test rig
Date: 2026-12-07
Commit: `d271ee45558af760ca063d880421b68c7ed6240b` on `wp05-live-rig`. CI: https://github.com/yansigit/agent-governance/actions/runs/47756382817.

## Scope

Unit tests of the rig, one local credential-free run, and the credential-free CI job on `d271ee45558af760ca063d880421b68c7ed6240b`. No live model call.

## Commands

Working directory `/agent/repos/agent-governance`. `go1.27.4` with `GOTOOLCHAIN=local`. Node `v22.23.4`. golangci-lint `2.15.0`. Postgres 16, role `governance`, database `governance`.

```sh
(cd testrig && golangci-lint run --build-tags integration ./...)
(cd testrig && go test -count=1 -timeout 180s ./...)
(cd endpoint/agent/runtime && go test -count=1 -timeout 60s .)
GOVERNANCE_TEST_DATABASE_URL=postgres://governance:governance@127.0.0.1:5432/governance?sslmode=disable make live-rig
```

## Unit tests

`go test -count=1 -timeout 180s ./...` in `testrig`: `ok` in 3.857s. `cmd/live-rig` has no tests and compiled.

`TestCredentialFreeStubDoesNotPassLiveChecks` runs five stub binaries. `detect`, `inventory`, `enforce`, `mcp`, and `kill` are `pass`. `live_enforce`, `live_mcp`, and `live_kill` are `SKIPPED-NO-CREDENTIALS`.

`TestLiveFailureDoesNotPassAndScrubsSecret` gives Claude Code a credential and a stub that prints it and exits. `live_enforce` is `fail`. The secret string is not in the JSON.

`TestCredentialsFileModeAndEnvOverride` rejects mode `0644`, lets the environment override the file, and does not keep `OPENAI_API_KEY` for Codex.

`TestLiveArgvShapes` checks Claude Code is not started with `--bare`, Codex uses `exec`, Grok uses `--single=`, and Antigravity uses `--print=`.

`TestMergeEnvReplacesExisting` checks a later `HOME` replaces an earlier one.

`endpoint/agent/runtime` `go test -count=1 -timeout 60s .`: `ok` in 0.650s. That run covered SIGTERM of the recorded process, no signal when the starttime stamp changed, and rejection of pid 1 and the agent's own pid.

## Integration tests

`make live-rig` is the integration run. It builds the control plane, gateway, hook, and endpoint agent, creates `governance_app`, migrates, enrols, and drives the five harnesses. Exit 0.

Versions printed by the binaries:

| Harness | Version |
|---|---|
| `claude-code` | 2.1.337 (Claude Code) |
| `opencode` | opencode v2.4.5 |
| `codex` | codex-cli 0.174.0 |
| `grok` | grok 2.0.13 (c886b8920efa, public 1.0.104) [unified] |
| `agy` | 1.5.25 |

Result table from that local run:

| Harness | detect | inventory | enforce | mcp | kill | live_enforce | live_mcp | live_kill |
|---|---|---|---|---|---|---|---|---|
| `claude-code` | pass | pass | pass | pass | pass | SKIPPED-NO-CREDENTIALS | SKIPPED-NO-CREDENTIALS | SKIPPED-NO-CREDENTIALS |
| `opencode` | pass | pass | pass | pass | pass | SKIPPED-NO-CREDENTIALS | SKIPPED-NO-CREDENTIALS | SKIPPED-NO-CREDENTIALS |
| `codex` | pass | pass | pass | pass | pass | SKIPPED-NO-CREDENTIALS | SKIPPED-NO-CREDENTIALS | SKIPPED-NO-CREDENTIALS |
| `grok` | pass | pass | pass | pass | pass | SKIPPED-NO-CREDENTIALS | SKIPPED-NO-CREDENTIALS | SKIPPED-NO-CREDENTIALS |
| `agy` | pass | pass | pass | pass | pass | SKIPPED-NO-CREDENTIALS | SKIPPED-NO-CREDENTIALS | SKIPPED-NO-CREDENTIALS |

Claude Code's kill detail was `harness`. The other four were `stand-in`.

## End-to-end tests

The same `make live-rig` command is the end-to-end path: install, enrol, inventory, hook deny, MCP decision, kill, and the summary. It completed.

## Live tests

None. No `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, `OPENAI_API_KEY`, `OPENROUTER_API_KEY`, `GEMINI_API_KEY`, `GOOGLE_GENERATIVE_AI_API_KEY`, `XAI_API_KEY`, or `CODEX_API_KEY` was set. The live checks were skipped, not passed.

Separate from the rig, the installed binaries were asked for help, and Antigravity and Grok were invoked once without a valid key to see which flag and which variable they read. Antigravity with `~/.gemini/antigravity-cli/settings.json` `{"modelProvider":"gemini"}` and `GEMINI_API_KEY` set to a dummy reached the Gemini API and returned HTTP 400 `API_KEY_INVALID`. `GOOGLE_API_KEY` alone did not. Grok `--single=` without `XAI_API_KEY` exited with "Not signed in" and named `XAI_API_KEY`. Those invocations are not live passes.

## User-perspective tests

An operator with Postgres, Go, and Node runs `make live-rig` and reads the Markdown table. That is what this run did. `make live-full` was not run.

## Performance

No performance claim. The run installed five harnesses and was not timed as a benchmark.

## Failures and negatives

No failed check in the credential-free local run or in CI run [47756382817](https://github.com/yansigit/agent-governance/actions/runs/47756382817). Live checks were skipped. `live_mcp` is specified to fail when credentials are present, because a policy decision is not a launch refusal.

The earlier run [47755494620](https://github.com/yansigit/agent-governance/actions/runs/47755494620) on `7e71e07e76e79e9ce6ea69a9e6bc3ef923f2ad4a` failed `live-rig` and therefore `ci-gate`. Claude Code `kill` was `fail`: `session start: status 400 {"error":"invalid"}`. The harness was still running at the 300ms check, then exited; `Wait` reaped it before the agent could read `/proc/<pid>/stat`. Registration now happens before `Wait`.

## CI result

`make live-rig` in job https://github.com/yansigit/agent-governance/actions/runs/47756382817/job/146420594233 exited 0. Table from that log:

| Harness | detect | inventory | enforce | mcp | kill | live_enforce | live_mcp | live_kill |
|---|---|---|---|---|---|---|---|---|
| `claude-code` | pass | pass | pass | pass | pass | SKIPPED-NO-CREDENTIALS | SKIPPED-NO-CREDENTIALS | SKIPPED-NO-CREDENTIALS |
| `opencode` | pass | pass | pass | pass | pass | SKIPPED-NO-CREDENTIALS | SKIPPED-NO-CREDENTIALS | SKIPPED-NO-CREDENTIALS |
| `codex` | pass | pass | pass | pass | pass | SKIPPED-NO-CREDENTIALS | SKIPPED-NO-CREDENTIALS | SKIPPED-NO-CREDENTIALS |
| `grok` | pass | pass | pass | pass | pass | SKIPPED-NO-CREDENTIALS | SKIPPED-NO-CREDENTIALS | SKIPPED-NO-CREDENTIALS |
| `agy` | pass | pass | pass | pass | pass | SKIPPED-NO-CREDENTIALS | SKIPPED-NO-CREDENTIALS | SKIPPED-NO-CREDENTIALS |

Claude Code's kill detail was `harness` (pid 5538). OpenCode, Codex, Grok, and Antigravity were `stand-in`. Versions: Claude Code 2.1.337, OpenCode 2.4.5, Codex 0.174.0, Grok 2.0.13 (public 1.0.104), Antigravity 1.5.25.

## Evidence

`go test` and golangci-lint output from this environment. `make live-rig` stdout, exit 0. The JSON results stayed in gitignored `testrig/out/`. CI log: https://github.com/yansigit/agent-governance/actions/runs/47756382817/job/146420594233. GitGuardian: https://github.com/yansigit/agent-governance/runs/146420580093.
