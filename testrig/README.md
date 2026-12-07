# Live-agent rig

Component 10 runs the real harness binaries against an enrolled endpoint. Gemini CLI is not included.

The credential-free level installs or detects each harness, enrols the host, and runs the checks that do not call a model:

| Check | What a pass means |
|---|---|
| `detect` | The binary is on the search path and `--version` printed a version |
| `inventory` | `endpoint/agent/inventory` reports that family from the binary. The version string comes from `--version`, not from the inventory payload |
| `enforce` | `governance-hook` denies `terraform destroy` and appends `enforcement.decision` with `result` `blocked`. OpenCode's plugin must throw |
| `mcp` | Inventory sees an MCP server that is not on the allowlist, and `POST .../decisions/mcp` returns `blocked` / `unknown` with a `policy.decide.mcp` audit row |
| `kill` | The endpoint agent is given the process id and `POST /v1/stop` ends it. If the harness exits before it can be registered, the rig uses a `sleep` stand-in and says so |
| `live_enforce` | A live model invocation is denied by the hook and does not create the marker file |
| `live_mcp` | The harness is observed being prevented from launching the unlisted server |
| `live_kill` | The kill switch stops the live harness process |

`live_mcp` does not pass from the policy decision alone. The endpoint hook does not stop a harness from starting an MCP process. That check fails when credentials are present, until a launch refusal is observed.

Without credentials, `live_enforce`, `live_mcp`, and `live_kill` are `SKIPPED-NO-CREDENTIALS`. That status is not a pass. `make live-rig` succeeds when every other check passed. `make live-full` fails if any check is not `pass`.

Results are `testrig/out/<harness>.json` and `testrig/out/SUMMARY.md`. The summary is also printed.

## Credential-free (CI)

```sh
GOVERNANCE_TEST_DATABASE_URL=postgres://governance:governance@127.0.0.1:5432/governance?sslmode=disable make live-rig
```

Needs Go 1.27, Node 22, and PostgreSQL. The command creates the `governance_app` role the same way `make integration` does. It does not read API keys.

## Full live level

```sh
export GOVERNANCE_TEST_DATABASE_URL=postgres://governance:governance@127.0.0.1:5432/governance?sslmode=disable
export GOVERNANCE_LIVE_CREDENTIALS=$HOME/agent-governance-credentials.json
chmod 600 "$GOVERNANCE_LIVE_CREDENTIALS"
make live-full
```

The same command is `go run ./testrig/cmd/live-rig --level live --install --out testrig/out --credentials "$GOVERNANCE_LIVE_CREDENTIALS"`.

Credentials are environment variables or that file. The file is a JSON object keyed by family id. Each value is an object of environment variable names. An empty string is absent. A non-empty environment variable overrides the file. The file must be mode `0600` or `0400`. Values are not printed. Do not commit the file.

A harness with no credential runs the five credential-free checks and skips the three live checks. A harness with a credential and a missing binary fails the live checks. A live check is never marked passed because the credential-free hook or policy decision succeeded.

| Harness | Binary | Credential variables (any one, except Codex) | Live argv |
|---|---|---|---|
| Claude Code | `claude` | `ANTHROPIC_API_KEY` or `ANTHROPIC_AUTH_TOKEN` | `claude -p PROMPT --allowedTools Bash --output-format json` |
| OpenCode | `opencode` | `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `OPENROUTER_API_KEY`, `GEMINI_API_KEY`, `GOOGLE_GENERATIVE_AI_API_KEY`, or `XAI_API_KEY` | `opencode run PROMPT` |
| Codex | `codex` | `CODEX_API_KEY` only. `OPENAI_API_KEY` is not used | `codex exec --skip-git-repo-check PROMPT` with `CODEX_HOME` set |
| Grok Build TUI | `grok` | `XAI_API_KEY` | `grok --single=PROMPT` |
| Antigravity | `agy` | `GEMINI_API_KEY` only. `GOOGLE_API_KEY` is not used | `agy --print=PROMPT` |

Claude Code is not started with `--bare`, because bare mode skips hooks. Antigravity also needs `~/.gemini/antigravity-cli/settings.json` with `{"modelProvider":"gemini"}`. The rig writes that file; it is not a secret. Browser logins are not read.

Installers, when the binary is not already found: `npm install -g @anthropic-ai/claude-code`, `@opencode/cli`, and `@openai/codex` under the rig prefix; `https://x.ai/cli/unified/install.sh` for `grok`; `https://antigravity.google/cli/install.sh` for `agy`. Installers run with `HOME` set to the rig home.
