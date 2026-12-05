# BUILD-REPORT

Package: `endpoint/agent` (inventory scanner) and `contracts/inventory` (ingest payload)
Component: WP0.5 component 3 — endpoint inventory
Date: 2026-12-05
Commit: implementation `74f5c3c14d601eab4e4fb8bd394291fda3b84651` on `wp05-endpoint-inventory`. The CI links below were added in a later docs commit.

## What was built

An endpoint scan that reads a home directory, project roots, and binary directories and returns one JSON report the control plane can ingest. The report type lives in `contracts/inventory` (`schema_version` 1). The scanner lives in `endpoint/agent/inventory`. Nothing was added under `services/`.

The scan detects five harness families and reports Cursor CLI and Grok Build TUI as one family, `grok`:

| Family | Generation | Binaries | Global config | Project config |
|---|---|---|---|---|
| `claude-code` | | `claude` | `~/.claude.json` (`mcpServers`, and `projects.<path>.mcpServers`) | `<project>/.mcp.json` |
| `opencode` | | `opencode` | `~/.config/opencode/opencode.json` and `.jsonc` (`mcp.servers`, plus legacy servers directly under `mcp`) | `<project>/opencode.json(c)` and `<project>/.opencode/opencode.json(c)` |
| `codex` | | `codex` | `~/.codex/config.toml` (`mcp_servers`) | `<project>/.codex/config.toml` |
| `grok` | `grok` | `grok` | `~/.grok/config.toml` (`mcp_servers`, `disabled_mcp_servers`) | `<project>/.grok/config.toml` |
| `grok` | `cursor` | `cursor`, `cursor-agent` | `~/.cursor/mcp.json` | `<project>/.cursor/mcp.json` |
| `agy` | | `agy` | `~/.gemini/config/mcp_config.json` | `<project>/.agents/mcp_config.json` |

A state directory with no config file is also evidence: `~/.claude`, `~/.codex`, `~/.grok`, `~/.cursor`, `~/.gemini/antigravity-cli`. `gemini` and a bare `agent` binary are not families. `~/.gemini/settings.json` is not read.

Each MCP entry becomes `family_id`, `name`, `transport` (`stdio` or `http`), `command_or_url`, `scope` (`global` or `project`), `config_path`, optional `project_path`, and `disabled`. SSE, streamable HTTP, and OpenCode `remote` are `http`. Env, headers, and URL userinfo, query, and fragment are not copied. A malformed file or server entry becomes a `malformed_config` finding; other files in the same scan are still reported.

`HashTools` is SHA-256 of the tool names, descriptions, and input schemas. Tool order and object-key order do not change the digest. Array order does. `ToolsetChange` compares that digest to the first sighting. The first sighting is not a rug pull. A later difference emits finding kind `toolset_change` (the design's `toolset_change` alert). The baseline hash is kept until the tools match it again. The scanner does not connect to an MCP server; the caller passes the tool list. A JSON sighting file (`OpenFileStore`) remembers the baseline across processes.

## Design sections

| Design | Status | What this package does |
|---|---|---|
| §4.1 item 1, inventory of coding agents | done for the five families, on fixtures | Detects Claude Code, OpenCode, Codex, Grok Build TUI, Antigravity, and legacy Cursor as `grok`. Gemini CLI is absent. Versions are not collected. |
| §4.1 item 1, every configured MCP server | partial | Global and project configs above are parsed. Plugin MCP files, OS managed configs, and Grok's compat read of Claude or generic `.mcp.json` are not re-listed under `grok`. |
| §4.1 item 1, tool-list hash | done | `contracts/inventory.HashTools`. Verified against an independent SHA-256 of the canonical document, not against a live server. |
| §4.1 item 1 and §2.5, rug pull | done for a supplied tool list | `toolset_change` when a known server's names, descriptions, or schemas differ from the first sighting. No live server was mutated. |
| §4.1 item 1, allowlist flagging | missing | The report has no `allowlist_status`. Flagging unknown servers is the control plane's policy step. |
| §6 `agent_installations`, `mcp_servers`, `mcp_toolset_snapshots` | partial | The JSON report carries family, evidence, transport, command or URL, toolset hash, and the current tool list. No PostgreSQL tables, tenant ids, or machine ids. |
| §7 `InventoryReport` | partial | The JSON body is defined. The mTLS endpoint channel is not. |
| §4.1 items 2–7 (hooks, control plane, spend, MCP allowlist enforcement, model policy, console, install) | missing | Left for other components. |

## Commands

Working directory: repository root. Toolchain: `go1.27.4 linux/amd64`, golangci-lint `v2.15.0`.

```sh
make fmt-check
make lint
make test
make ci
```

Race detector, not part of `make ci`:

```sh
# inside each module from `go list -m -f '{{.Dir}}'`
go test -race -count=1 ./...
```

## Test results

`make ci` exited 0. `gofmt -l` printed nothing. golangci-lint reported `0 issues` in every module. `go test` reported `ok` for every module, including `contracts/inventory` and `endpoint/agent` (the `inventory` package).

`go test -race -count=1 ./...` in each module exited 0. The race detector is not in CI.

Counts and the failures from the first red runs: `endpoint/agent/TEST-REPORT.md`.

## Evidence

- Scanner: `endpoint/agent/inventory/`
- Payload: `contracts/inventory/`
- Fixture trees: `endpoint/agent/inventory/testdata/fleet`, `testdata/malformed`, `testdata/cursor-only`, `testdata/gemini-only`
- Local `make ci` exit 0, as above
- GitHub Actions run `47580828700` on pull request #3, event `pull_request`, head `74f5c3c14d601eab4e4fb8bd394291fda3b84651`: conclusion `success`. https://github.com/yansigit/agent-governance/actions/runs/47580828700
  - `format` success, https://github.com/yansigit/agent-governance/actions/runs/47580828700/job/145864642342
  - `lint` success, https://github.com/yansigit/agent-governance/actions/runs/47580828700/job/145864642547
  - `unit-tests` success, https://github.com/yansigit/agent-governance/actions/runs/47580828700/job/145864642555
  - `ci-gate` success, https://github.com/yansigit/agent-governance/actions/runs/47580828700/job/145864853454
- GitGuardian Security Checks on the same commit: success, "No secrets detected". https://github.com/yansigit/agent-governance/runs/145864638727
- `release` did not run. It is not triggered by pull requests.

## Honest negatives

- No harness binary was executed. Versions are empty. Every detection in this package was checked against fixture trees and temp directories only. Live agents are component 10.
- Tool lists are not inside the config files this scanner reads. Hashing and rug-pull detection run on a tool list the caller supplies. This package does not speak MCP.
- `command_or_url` for stdio includes arguments. A token passed as an argument would be reported. Env maps, headers, and URL userinfo or query are omitted. The tests use the marker `fixture-env-secret`, which is not a credential.
- Grok Build also loads `~/.claude.json` and project `.mcp.json` for compatibility. Those files are attributed to `claude-code`, not copied onto `grok`. A grok-only machine that relies on that compat import will not show those servers under `grok`.
- Antigravity plugin `mcp_config.json` files, and system managed configs (`/etc/opencode`, Claude managed MCP, and similar), are not scanned.
- `CLAUDE_CONFIG_DIR`, `XDG_CONFIG_HOME`, and `CODEX_HOME` are not read. Paths are under the home directory passed to `Collect`.
- The bare binary name `agent` is not treated as Cursor. The legacy names detected are `cursor` and `cursor-agent`.
- `~/.cursor` is shared with the desktop app. A desktop-only install is reported as the cursor generation of family `grok`.
- Allowlist status, enrolment, and the gateway are not in this package.
- `go test ./...` at the repository root still fails. Use `make test`. That is the scaffold's layout, unchanged.
- The race detector passed locally and is not in the CI job.
- The Actions run above is for commit `74f5c3c`, the parent of the commit that records this URL. A docs-only follow-up does not re-prove the Go tests by itself. CI on that follow-up is a separate run.

## Out of scope

Hooks and local enforcement, the control-plane services (built on `wp05-control-plane-core`), policy allowlists, spend, the console, Helm, Terragrunt, and live agent probes. Gemini CLI was not added as a family.
