# BUILD-REPORT

Package: `testrig` and `endpoint/agent/runtime` (process signal on session stop)
Component: WP0.5 component 10 — live-agent test rig
Date: 2026-12-07
Commit: rig implementation `c660c4729cd26832a2d7c3c88ad572b93a56eedf`; process signal `0df93e2321e74d13f297c0a24f52dccbb443d16f`; kill registration `d271ee45558af760ca063d880421b68c7ed6240b` on `wp05-live-rig`. The CI links below are for that commit.

## What was built

`testrig/cmd/live-rig` installs or detects Claude Code, OpenCode, Codex, the Grok Build TUI, and Antigravity, enrols this machine through the gateway, and writes one JSON result per harness plus `SUMMARY.md`. Gemini CLI is not a harness.

Credential-free checks, which do not call a model:

- `detect` — the binary is found and `--version` printed a non-empty version.
- `inventory` — `endpoint/agent/inventory` reports that family from the binary. The version text is the `--version` output. The inventory payload still has no version field.
- `enforce` — `governance-hook` denies `terraform destroy` and the local audit chain has `enforcement.decision` with `result` `blocked`. OpenCode also runs `plugin.mjs`, which must throw.
- `mcp` — inventory sees `unlisted-mcp-server`, and `POST /v1/tenants/{id}/policies/{id}/decisions/mcp` returns `blocked` / `unknown` with a `policy.decide.mcp` audit row.
- `kill` — the endpoint agent records the process id and `POST /v1/stop` with scope `session` ends it. `endpoint/agent/runtime` sends SIGTERM only when `/proc/<pid>/stat` starttime still matches the process that was registered. If the harness has already exited, the rig starts `sleep` and says the stopped process was a stand-in.

`live_enforce`, `live_mcp`, and `live_kill` need a model call. With no credential they are `SKIPPED-NO-CREDENTIALS`. That status is not a pass. `make live-rig` fails when any non-live check is not `pass`. `make live-full` fails unless every check is `pass`.

Credentials are environment variables or `GOVERNANCE_LIVE_CREDENTIALS` / `--credentials`. The file must be mode `0600` or `0400`. Values are not printed. A value of length 8 or more is replaced with `[REDACTED]` in result details. Nothing in this package is a harness login.

The scan home is the rig directory, not the operator's home. Installers run with `HOME` set to that directory.

## Commands

Working directory `/agent/repos/agent-governance`. Toolchain `go version go1.27.4 linux/amd64` (`GOTOOLCHAIN=local`) and Node `v22.23.4`. golangci-lint `2.15.0`.

```sh
gofmt -w testrig/*.go testrig/cmd/live-rig/*.go
(cd testrig && golangci-lint run --build-tags integration ./...)
(cd testrig && go test -count=1 -timeout 180s ./...)
(cd endpoint/agent/runtime && go test -count=1 -timeout 60s .)
GOVERNANCE_TEST_DATABASE_URL=postgres://governance:governance@127.0.0.1:5432/governance?sslmode=disable make live-rig
```

The database URL is the throwaway already used by `make integration`. The live-rig command creates `governance_app` the same way.

## Test results

`testrig` tests passed (`ok`, 3.857s). golangci-lint reported `0 issues`. `endpoint/agent/runtime` tests passed when the process signal was added (`ok`, 0.650s).

`make live-rig` exited 0. The printed summary is in `testrig/TEST-REPORT.md`. Claude Code's kill stopped the harness process. OpenCode, Codex, Grok, and Antigravity had already exited, so those kills stopped a `sleep` stand-in and the detail says so. The three live checks were `SKIPPED-NO-CREDENTIALS` for every harness.

## Evidence

Local summary: the `make live-rig` stdout captured in this environment (exit 0). JSON files were written under `testrig/out/`, which is gitignored because it holds enrolment keys.

CI on `d271ee45558af760ca063d880421b68c7ed6240b`: [run 47756382817](https://github.com/yansigit/agent-governance/actions/runs/47756382817). `live-rig` job: https://github.com/yansigit/agent-governance/actions/runs/47756382817/job/146420594233. GitGuardian: https://github.com/yansigit/agent-governance/runs/146420580093 (no secrets). The earlier run [47755494620](https://github.com/yansigit/agent-governance/actions/runs/47755494620) failed Claude Code's kill before registration was moved ahead of `Wait`.

## Honest negatives

No harness API key was available. No live model call was attempted, and none was marked passed.

`live_mcp` does not pass when credentials exist. The policy decision is the `mcp` check. The endpoint hook does not stop a harness from launching an MCP process, and this rig does not observe that refusal. With credentials, `live_mcp` fails on purpose.

Inventory does not store a version. The rig records `--version` beside the scan.

The credential-free kill is the harness process only when that process is still running when the session is registered. `Wait` is not called before registration, because it reaps the pid and the agent can no longer read `/proc/<pid>/stat`. A harness that exits in that gap is `sleep`, and the detail says so. CI run 47755494620 failed Claude Code's kill for that reason before this change.

Grok's one-shot flag `--single` and Antigravity's `--print` were read from those binaries' help and a no-credential invocation. Claude Code `-p`, OpenCode `run`, and Codex `exec --skip-git-repo-check` match those CLIs' help. A full live run with real keys has not been executed.

`docs/design-unified-product-build.md` does not describe this component. The behavior follows the product design's inventory, enforcement, MCP allowlist, and kill switch, and the harness list in `contracts/harness`.

## Out of scope

Gemini CLI. Console changes. Publishing images. Merging to `main`.
