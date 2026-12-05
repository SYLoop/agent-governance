# TEST-REPORT

Package: `endpoint/agent` (inventory scanner) and `contracts/inventory` (ingest payload)
Component: WP0.5 component 3 — endpoint inventory
Date: 2026-12-05
Commit: implementation `74f5c3c14d601eab4e4fb8bd394291fda3b84651` on `wp05-endpoint-inventory`. The CI links below were added in a later docs commit.

## Scope

Tests for harness detection, MCP config parsing, canonical tool-list hashes, rug-pull findings, and the inventory JSON report. Fixture trees stand in for developer machines. No live coding agent, MCP server, or control plane was contacted.

## Commands

Repository root. `go version go1.27.4 linux/amd64`. golangci-lint `2.15.0`.

```sh
make ci
```

`make ci` is `make fmt-check`, then `make lint`, then `make test`. Lint and test run inside each `go.work` module. The inventory tests run as part of `endpoint/agent` (`go test ./...` there includes `./inventory`) and `contracts/inventory`.

Separate local command, not in CI:

```sh
# inside each module from `go list -m -f '{{.Dir}}'`
go test -race -count=1 ./...
```

## Unit tests

`make test` after the lint cache was warm: every module `ok`, `make ci` exit 0.

| Package | Result | Tests |
|---|---|---|
| `contracts/inventory` | pass, 10 tests (14 including subtests) | `TestHashToolsStableVector` (digest `916cea27304f390bcac1259b5448bd5fbfce27dea09c9e954223e8688d436bdf`, key order and tool order do not change it), `TestHashToolsEmptyList` (SHA-256 of zero bytes), `TestHashToolsSchemaEscapingAndUnicode` (HTML-sensitive schema and `café`), `TestHashToolsRejectsEmptyNameAndBadSchema`, `TestHashToolsDefinitionChange`, `TestReportJSONShape`, `TestToolsetChangeFirstSightingIsNotARugPull`, `TestToolsetChangeSameDefinitionsAreNotARugPull`, `TestToolsetChangeDefinitionEditsAreARugPull` (description, schema, added tool, removed tool), `TestToolsetChangeRevertMatchesBaseline` |
| `endpoint/agent` | pass, 1 test | `TestName` still expects `endpoint-agent` |
| `endpoint/agent/inventory` | pass, 19 tests (24 including subtests) | Command quoting, URL secret stripping, JSONC block comments, missing home, missing project, binaries not executed, PATH vs explicit `BinDirs`, directory-only signals (claude, codex, grok, cursor, agy) and a negative gemini settings file, a bad server entry kept beside a valid one, rug-pull positive and negative (reorder is not a pull, description edit is, a third edit stays against the original baseline, restore clears it, an unmatched server does not), nil store hashes without a finding, file-store reopen, one finding for two config entries with the same identity, schema change |
| `testrig` | pass | Layout, `go.work`, and module path checks now include `contracts/inventory` |
| other modules | pass | Unchanged scaffold tests |

`gofmt -l` was empty. golangci-lint v2.15.0 reported `0 issues` in each module. The first lint of `endpoint/agent` failed on one staticcheck `QF1001` in `jsonc.go` (De Morgan). That condition was rewritten. The rerun reported `0 issues`.

`go test -race -count=1 ./...` in each module exited 0 (about 1.0s per module, inventory about 1.0s).

## Integration tests

These run inside `go test ./...` in `endpoint/agent`. There is no separate CI job. They read on-disk fixture trees and, for the rug pull, a JSON sighting file.

| Test | Result | What it walks |
|---|---|---|
| `TestFixtureFleet` | pass | Home and project configs for all five families, legacy Cursor `mcp.json` beside `~/.grok/config.toml`, Gemini CLI `settings.json` and `gemini` / `agent` binaries present and not reported. 21 MCP servers. No `malformed_config`. Report JSON has no `fixture-env-secret`, no env values, no header names from the fixtures. |
| `TestFixtureMalformedConfigs` | pass | Broken JSON, JSONC, and TOML for every family, plus one valid OpenCode server (`kept` / `echo ok`) that still appears. Each broken path has a `malformed_config` finding. The secret marker is not in the report. |
| `TestFixtureCursorGenerationOnly` | pass | `cursor` binary and `~/.cursor/mcp.json` only. One installation, family `grok`, generation `cursor`. |
| `TestFixtureGeminiCLIIsNotAFamily` | pass | `gemini` binary and `~/.gemini/settings.json` only. Empty report. |
| `TestFixtureFleetRugPull` | pass | Fleet scan, file store, first tool list stored, reopened store, added `delete_index` tool emits one `toolset_change` whose previous hash is the first sighting. |

No test talked to a running control plane. GitHub Actions did execute `.github/workflows/ci.yml` on pull request #3. Run `47580828700` (event `pull_request`, head `74f5c3c14d601eab4e4fb8bd394291fda3b84651`) concluded `success`: `format` https://github.com/yansigit/agent-governance/actions/runs/47580828700/job/145864642342, `lint` https://github.com/yansigit/agent-governance/actions/runs/47580828700/job/145864642547, `unit-tests` https://github.com/yansigit/agent-governance/actions/runs/47580828700/job/145864642555, `ci-gate` https://github.com/yansigit/agent-governance/actions/runs/47580828700/job/145864853454. Run page: https://github.com/yansigit/agent-governance/actions/runs/47580828700. The `release` workflow was not triggered. GitGuardian Security Checks on the same commit succeeded and reported no secrets: https://github.com/yansigit/agent-governance/runs/145864638727. This is CI for the inventory commit, not a live control plane.

## End-to-end tests

None. There is no enrolled machine, control-plane ingest, or console. The report is built in memory and checked in process.

## Live tests

None. No Claude Code, OpenCode, Codex, Grok Build, Cursor CLI, or Antigravity binary was run, and no MCP server was dialed. Component 10 is the live pass. Detections in this package are fixture-only:

- Claude Code user, local, and project MCP files
- OpenCode JSONC v2 and legacy `mcp.<name>`
- Codex `config.toml`, including a nested tool-approval table that must not drop the server
- Grok `config.toml` and `disabled_mcp_servers`
- Legacy Cursor `mcp.json` (global and project), reported as family `grok`
- Antigravity `mcp_config.json` (`serverUrl` and `disabled`)
- Negative: Gemini CLI settings and the `gemini` binary

## User-perspective tests

A developer (or the future endpoint process) can point `Collect` at a home directory and a project and get installations plus MCP servers without starting those agents. That path is what `TestFixtureFleet` runs. They cannot enrol the machine or see the console. Checked by reading the report struct and its JSON, not in a browser. This package has no UI.

## Performance

No performance claim. Inventory tests finished in under 0.01s without the race detector (0.008s for `endpoint/agent/inventory`, 0.002s for `contracts/inventory` on this machine). That is a fixture scan, not a laptop full of agents.

## Failures and negatives

These failed before the final run. They are not still failing.

- `contracts/inventory` tests failed to compile first (`HashTools`, `Tool`, then `ToolsetChange`, then `Report` were undefined). That was the test written before the implementation. The final run passes, and the hardcoded digests match a separate Python SHA-256 of the same canonical document.
- `endpoint/agent/inventory` tests failed to compile (`Collect` and `Options` undefined) before the scanner existed.
- `TestFixtureFleet` then failed once: the Grok fixture put `disabled_mcp_servers` after `[mcp_servers.linear]`, so TOML attached it to that server and `linear` was not disabled. The key was moved to the root of the file. The rerun passes.
- First `make lint` failed: staticcheck `QF1001` on a block-comment loop in `jsonc.go`. The condition was rewritten. `make ci` then exited 0.
- `go test ./...` at the repo root still fails with `directory prefix . does not contain modules listed in go.work`. `make test` is the command CI runs.
- Race detector is local only. CI does not pass `-race`.
- No live agent, no MCP connection, and no control-plane ingest. Malformed-config coverage is the fixture set plus one partial JSON object, not every syntax error each parser can produce.
- A grok compat import of Claude's files is not asserted, because the scanner does not attribute those files to grok.
- GitHub Actions run `47580828700` on pull request #3 (`pull_request`, head `74f5c3c14d601eab4e4fb8bd394291fda3b84651`) concluded `success` for `format`, `lint`, `unit-tests`, and `ci-gate`. https://github.com/yansigit/agent-governance/actions/runs/47580828700. GitGuardian succeeded with no secrets found. `release` was not in the run. That Actions run is CI for the implementation commit, not a live control plane. The commit that records this URL is a docs follow-up and does not, by itself, re-prove the Go tests.

## Evidence

Uncached `make test` lines from the `make ci` that followed the lint fix (a later `make ci` was cached and still exited 0):

```text
ok  	github.com/yansigit/agent-governance/contracts/harness	0.001s
ok  	github.com/yansigit/agent-governance/contracts/inventory	0.002s
ok  	github.com/yansigit/agent-governance/contracts/rbac	0.001s
ok  	github.com/yansigit/agent-governance/endpoint/agent	0.001s
ok  	github.com/yansigit/agent-governance/endpoint/agent/inventory	0.008s
ok  	github.com/yansigit/agent-governance/services/api	0.001s
ok  	github.com/yansigit/agent-governance/services/audit	0.001s
ok  	github.com/yansigit/agent-governance/services/gateway	0.001s
ok  	github.com/yansigit/agent-governance/services/policy	0.001s
ok  	github.com/yansigit/agent-governance/testrig	0.002s
```

`make ci` exit 0 on this machine after the lint fix. golangci-lint `0 issues` per module.
