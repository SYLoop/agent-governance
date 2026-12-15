# Agent Governance

> **Status: experimental, private, not released.** This is a solo side project. It is not a security
> boundary and has not been run against a real team. Do not deploy it to protect anything that matters.

Agent Governance puts guardrails around AI coding agents (Claude Code, OpenCode, Codex, Grok Build) on a
developer machine: it inventories the agents and their MCP servers, checks a tool call against a local
policy before it runs, and records what happened on a tamper-evident ledger the developer can read.

It guards against accidents (an agent running `rm -rf`, `terraform destroy`, a force-push) and keeps an
audit trail. It does not stop a developer who wants to bypass it: hooks are opt-in and can be removed.
What a hook can and cannot stop, and which bypasses are detected, is in
[`docs/threat-model.md`](docs/threat-model.md).

## Direction (2026-12-15)

Two independent reviews found that the repository was a broad demo rather than an installable product,
and that the core path was not wired end to end. The project is re-scoped to a **local-first endpoint
pack** first and a thin single-tenant team server second. The plan is
[`docs/plan-local-first.md`](docs/plan-local-first.md). Work that is out of that scope is frozen and
listed in [`labs/README.md`](labs/README.md); it stays in the tree for history and is not maintained.

## Works today / not wired yet

Status on branch `claude/local-first-pivot`. "Rig" means the real harness binary ran in
`testrig/localpack` (Claude Code 2.1.347, OpenCode 1.19.6) with a **scripted stand-in for the
model API** (`fake-anthropic.mjs`): the harness, its hook wiring, agov, the ledger and the processes
are real; the tool calls were scripted, not chosen by a model. "Live" means one OpenCode run with a
real model (`opencode-go/deepseek-v4.1-flash`, `testrig/localpack/TEST-REPORT.md`); there is no live
Claude Code run yet. "Tests" means unit or CLI tests in this repository.

### Local pack (`agov`, `endpoint/agent/local`, `endpoint/agent/cmd/agov`)

| Area | Works today | Not wired yet |
|---|---|---|
| Install / uninstall | `agov install` registers the hook for Claude Code (`settings.json`: PreToolUse with matcher-level `onFailure: block`, PostToolUse, SessionStart) and OpenCode (`file://` plugin entry in `opencode.json`), writes a default policy, is idempotent, keeps the user's own hooks and plugins, backs up the first edit, refuses invalid JSON and `opencode.jsonc`. `agov uninstall` removes only agov's entries. Tests + rig | Codex and Grok Build fragments are written but have no recorded payload and no rig run. JSONC configs are not edited. Windows not tried; macOS not tried |
| Pre-execution policy | Destructive shell outside the workspace (`rm -rf` inside the cwd is allowed), terraform destroy, DROP/TRUNCATE (psql/mysql/sqlite3 and SQL in MCP tool input), force-push (held), `kubectl delete namespace`, aws/gcloud/az delete calls, secret reads; deny with a reason the agent sees. Rig: blocked calls did not run and the agent received the agov reason | Classifier is lexical, not a shell parser (see threat model). Force-push is held for every branch, not only protected ones |
| MCP allowlist and model rules | Evaluated in the hook: server identity from the harness config, unknown servers flagged or denied, a tool name never seen on a server counts as a toolset change (rug pull); model rules use the model in the Claude Code payload. Tests | Tool lists are names seen in hook payloads, not the server's full tool list (agov does not start MCP servers). OpenCode does not send the model in tool calls |
| Ledger | SQLite hash chain, redaction before write, `agov log / verify / export`, tail-truncation check; proposal, approval, decision and result share ids. Tests + rig | Tamper-evident only: a full rewrite is not detectable locally (no external anchor until the team server) |
| Hold and approve | Held call waits for `agov approve <id>`; approver is the OS account; timeout denies. Rig: `chmod 777` held, approved by `user:dev`, then ran | No desktop prompt. The approver identity is the local OS user, not an authenticated team identity |
| Spend | Durable usage table; Claude Code tokens from the transcript (cost from Claude Code's own `cost-state` when written), OpenCode cost/tokens from `message.updated`; token and USD caps, warn at 80% (ledger), hold at 100%. Rig (Claude Code): token cap held a call | Claude Code print mode writes cost only at session end, so USD caps act late; token caps act mid-session. Costs are harness estimates, never compared with an invoice. OpenCode usage events not yet confirmed in a rig run |
| Local kill | `agov kill --session/--all` writes the block, then SIGTERM/SIGKILL of the recorded harness process (start-time check against pid reuse). Rig and live: real `claude` and `opencode` processes stopped, with their running tool commands; a new session was denied while `--all` was set | Linux `/proc` only for finding the harness pid; macOS untested |
| Bypass detection | `agov status` (and every SessionStart) records a removed or edited hook, Claude Code sessions with tool calls but no ledger entries, and a broken chain as gaps. Rig: hook removed by hand was reported | Recorded, not prevented. OpenCode session storage is not read. A developer who removes agov itself leaves no local record |
| Inventory | `agov inventory`: harnesses, MCP servers, config-hash changes recorded in the ledger. Tests | Not run on a real developer machine yet |

### Server side (Phase 2, unchanged from WP0.5)

| Area | Works today | Not wired yet |
|---|---|---|
| Control plane | Registry, versioned policy, push and ack, hash-chained audit in PostgreSQL (`services/`) | The endpoint does not pull policy; the local pack does not upload |
| Spend service | `services/spend` computes cap decisions | Process memory; empty after a restart |
| Kill switch (remote) | Control plane marks a session killed; `endpoint/agent/cmd/agent` long-polls | Poller not installed; `X-Tenant-ID` auth; console kill page uses its in-memory catalog unless `CONSOLE_CONTROL_URL` is set |
| Console | Local sign-in, RBAC roles, inventory, audit search | No SSO; approvals queue not fed by endpoint holds |
| Self-host install | `deploy/install.sh` (Compose), `install-endpoint.sh` enrols over mTLS | Does not install the hook or poller. Helm rendered only; EKS module is a stub |

Performance numbers in `BUILD-REPORT.md` and `acceptance/TEST-REPORT.md` are loopback measurements of one
API process. They are component measurements, not evidence about a team deployment.

### Try the local pack

```sh
cd endpoint/agent && go build -o ~/bin/agov ./cmd/agov   # in a container per the host rule
agov install                      # detected harnesses; or --harness claude-code,opencode
agov log; agov holds; agov approve <id>; agov kill --session <id>; agov status; agov uninstall
bash testrig/localpack/build.sh && docker run ... run-claude-code.sh   # see testrig/localpack/README.md
```

## What this does not claim

- Not a security boundary against a developer or a compromised machine.
- Not compliance-ready: there is no control mapping, retention enforcement, WORM storage or external anchoring.
- Not "remote kill in seconds" for real agents: only a synthetic process has been stopped.
- Not five-harness coverage: depth is Claude Code and OpenCode first; Codex and Grok Build have hook fragments but no run; Antigravity is detect-only.
- Validated with a real model only once, on OpenCode with DeepSeek v4.1 Flash; Claude Code ran only with a scripted API stand-in.

## Component history (WP0.5)

The repository was built as twelve WP0.5 components. Per-component reports stay in each package
(`BUILD-REPORT.md`, `TEST-REPORT.md`) and the rollup is the root [`BUILD-REPORT.md`](BUILD-REPORT.md).
Product design: [`docs/design-agent-governance-product.md`](docs/design-agent-governance-product.md); where it
and the plan disagree, the plan wins. Operator walkthrough of the server path:
[`docs/quick-start.md`](docs/quick-start.md).

## Layout

Sibling directories match the product boundaries, so later work lands inside an existing directory instead of inventing a new top-level. Go modules are tied together by `go.work` (Go 1.27). There is no root library module.

| Path | What lands here |
|---|---|
| `contracts/audit` | Audit writer the spend ledger and inventory call |
| `contracts/harness` | Coding-agent family ids shared by inventory and the test rig |
| `contracts/inventory` | Inventory report payload the control plane ingests |
| `contracts/policy` | Policy document shared by the engine and the API |
| `contracts/rbac` | Console roles: `admin`, `approver`, `viewer`, `auditor` |
| `contracts/registry` | Tenant, user, endpoint, and harness inventory types |
| `contracts/spend` | Usage events, cap status, and budget decisions |
| `services/api` | Control-plane REST API (console, CLI, admin) |
| `services/audit` | Hash-chained audit log |
| `services/gateway` | Endpoint channel: enrolment, heartbeat, events, control |
| `services/policy` | Policy engine |
| `services/spend` | Spend ledger, pricing table, budget caps, and the decision API |
| `services/store` | PostgreSQL persistence for the control plane |
| `endpoint/agent` | Endpoint agent. `inventory` scans harnesses and MCP configs. `enforce` is the pre-execution hook |
| `console/` | Web UI. Not Backstage |
| `deploy/helm/` | Helm chart for a self-hosted control plane |
| `deploy/terragrunt/` | Terragrunt/OpenTofu modules for the customer AWS install. Apply waits for an AWS login |
| `testrig/` | Live-agent test rig. Credential-free in CI; full live run is manual |
| `acceptance/` | Operator journeys and the load generator (WP0.5 component 11) |
| `docs/templates/` | `TEST-REPORT`, `BUILD-REPORT`, and `COMPLETION-REPORT` templates |

PostgreSQL, Redis, and NATS are runtime dependencies of the control plane. They are not Go modules. The install package declares them.

`contracts/` exists so later packages share one harness list, one role list, and one spend decision vocabulary. The design text still names an older harness enum; the contract below is the one to code against.

Spend tracking (WP0.5 component 6) is `services/spend`. It implements `contracts/spend.Recorder` and `Reader`, and it appends audit events through `contracts/audit.Writer` (`*store.DB` is that writer). It does not own the registry, the policy engine, or endpoint inventory. Enforcement calls `Decide`. Reports: `services/spend/BUILD-REPORT.md` and `services/spend/TEST-REPORT.md`.

## Harness families

`contracts/harness` is the inventory set:

| ID | Product | Also detected as |
|---|---|---|
| `claude-code` | Claude Code | |
| `opencode` | OpenCode | |
| `codex` | Codex | |
| `grok` | Grok Build TUI | `cursor` (legacy generation; Cursor was rebranded Grok Build on 2026-11-30) |
| `agy` | Antigravity | |

Gemini CLI is not a family. Cursor CLI is not its own family; inventory records it as `grok`.

## Inventory report

`endpoint/agent/inventory` scans a home directory and project roots. It detects the five families above (Cursor CLI and Grok Build TUI as one `grok` installation) and parses each family's MCP config. `contracts/inventory` is the JSON report (`schema_version` 1) the control plane ingests: installations, MCP servers, toolset snapshots, and findings. A `toolset_change` finding is a rug pull against the first sighting of that server's tool list. Env values, headers, and URL userinfo or query strings are not part of the report.

## Pre-execution enforcement

`endpoint/agent/cmd/hook` is the `governance-hook` binary. Claude Code, Codex, the Grok Build TUI, legacy Cursor, and Antigravity run it as a command hook before a tool call. OpenCode loads `endpoint/agent/enforce/opencode/plugin.mjs`, which throws from `tool.execute.before` after the same binary decides. The hook classifies the call (destructive shell, terraform destroy, production DB, force-push, secret read, secret exfiltration, network egress, privileged ops), evaluates the versioned policy document, and returns allow or deny without running the command. A hold waits for `governance-hook decide` until `GOVERNANCE_HOLD_TIMEOUT` (default 2m) and then denies. Decisions are appended to a local hash chain with the same seal as `services/audit`.

Budget state is not computed in this package. `GOVERNANCE_SPEND_URL` posts to component 6 `POST /v1/decisions` (`allow`, `warn`, or `hold`). `hold` pauses the call. `warn` is recorded and does not override a policy deny.

## Console roles

`contracts/rbac`: `admin`, `approver`, `viewer`, `auditor`. Names are lowercase. `Parse` rejects any other string, including mixed case.

## Install

A first-time admin starts here: [`docs/quick-start.md`](docs/quick-start.md).

```sh
./deploy/install.sh
./deploy/install-endpoint.sh --url https://127.0.0.1:8443 --token <token> --ca-file deploy/.local/ca.crt
```

The AWS path is [`deploy/terragrunt`](deploy/terragrunt/README.md). `bash deploy/terragrunt/scripts/install.sh` checks that tree offline and does not apply. Apply waits for an AWS login. The EKS module is a stub.

`deploy/install.sh` builds the images and does not push them. Image publication is the `release` workflow, which runs on `main` and on version tags, not on pull requests. The API image includes the MCP and model decision routes, the kill-switch and session-event routes, and the in-memory spend routes; the control plane migrates those tables on startup. Spend tracking is a library in `services/spend`. This API process mounts that handler in memory. The same handler can run as its own process; this compose file does not start one. The endpoint install does not start the kill poller. That process is `endpoint/agent/cmd/agent`, and it calls the API with `X-Tenant-ID` rather than the enrolment mTLS channel.

## MCP allowlist and model policy

A policy version may include `mcp` and `models`. The local pack's hook (`agov hook`) evaluates both before a tool call; the older `governance-hook` binary and the control-plane tool-call evaluation ignore both. A missing section is not an allow: the decision says `configured: false` and effect `unset`.

`mcp` lists allowed servers by stdio command, http URL, or package token, and may pin the tool-list hash from inventory. `unknown_mode` and `rug_pull_mode` are `flag` or `deny` (empty means deny). `flag` yields `flagged`. `deny` and `block` yield `blocked`. A server that matches no entry is unknown. A pinned hash that differs from the observed hash, or a `toolset_change` finding on an allowlisted server that was not re-pinned to the current hash, is a rug pull. A pin with no observed hash yet is `flagged` with reason `hash_unobserved`, so the endpoint can still list tools. Globs are the same as path rules: `*` stays inside one `/` segment and `**` crosses segments. The most specific matching entry wins.

`models` allows or denies model ids (globs) and providers per harness. Empty harness matches every harness. `cursor` and `grok` are one family. An empty default denies. Provider is the usage's provider when set, otherwise the segment before `/`, otherwise a prefix heuristic (`claude` → `anthropic`, `gpt` → `openai`, `gemini` → `google`, `grok` → `xai`). Inventory reports do not carry model ids; the caller passes usage.

Enforcement calls `POST /v1/tenants/{tenantID}/policies/{policyID}/decisions/mcp` and `.../decisions/models` with a version (`0` is latest). `POST /v1/tenants/{tenantID}/endpoints/{endpointID}/decisions/mcp` and `.../decisions/models` use the assigned version. Precedence is endpoint, then user, then team, then tenant. Each call appends `policy.decide.mcp` or `policy.decide.model` to that tenant's audit chain. URL userinfo, query, and fragment are removed before the decision is returned or stored.

## Develop

Commands run from the repository root. CI uses the Go version in `go.work`.

```sh
make fmt
make fmt-check
make lint
make test
make ci
GOVERNANCE_TEST_DATABASE_URL=postgres://governance:governance@127.0.0.1:5432/governance?sslmode=disable make integration
```

`make integration` runs `go test -tags integration` in each module. It needs PostgreSQL and creates a non-superuser role `governance_app` with the password `governance_app` in that database. That password is a throwaway for local and CI databases.

`services/api/cmd/controlplane` serves the HTTP API. It reads `GOVERNANCE_ADMIN_DATABASE_URL`, `GOVERNANCE_APP_DATABASE_URL`, and optional `GOVERNANCE_APP_ROLE` (default `governance_app`) and `GOVERNANCE_HTTP_ADDR` (default `127.0.0.1:8080`).

`make lint` requires [golangci-lint](https://github.com/golangci/golangci-lint) v2.15.0 (`golangci-lint` on `PATH`). `make test` runs `go test ./...` inside each module in `go.work`. The repository root is not a Go module, so `go test ./...` at the root fails, and so does a pattern such as `./services/...` that starts above several modules.

`make e2e` runs the console browser tests. It needs Node, Playwright's Chromium, and `GOVERNANCE_TEST_DATABASE_URL`. The e2e seed wipes that database.

`make live-rig` is the credential-free harness rig. It needs PostgreSQL, Go, Node 22, and network access to install harnesses. It does not read API keys. `make live-full` is the same rig with model calls; credentials are environment variables or `GOVERNANCE_LIVE_CREDENTIALS`. See [`testrig/README.md`](testrig/README.md).

`make journeys` installs the stack and runs the operator journeys. `make perf-smoke` measures a short load against a Postgres the script starts itself. The full load is `bash acceptance/perf/run.sh full`, and the same command is the manual `perf` workflow.

## CI

| Workflow | File | When it runs |
|---|---|---|
| `ci` | `.github/workflows/ci.yml` | Pull requests, and pushes to `main` |
| `perf` | `.github/workflows/perf.yml` | Manual `workflow_dispatch` only |
| `release` | `.github/workflows/release.yml` | Pushes to `main`, and tags `v*.*.*` |

`ci` jobs: `format` (`gofmt`), `lint` (golangci-lint), `unit-tests` (`make test`), `integration-tests` (Postgres 16, `make integration`), `install-e2e`, `e2e` (Playwright, `make e2e`), `live-rig` (credential-free harness rig, `make live-rig`, then a check that skipped model checks are not passes), `user-journeys` (`acceptance/journeys/operator.sh`), `perf-smoke` (`acceptance/perf/smoke.sh`), `secret-scan` (gitleaks), `supply-chain` (Syft SBOM, Grype, govulncheck, npm audit), and `gitguardian` (the GitGuardian check on pull requests). `ci-gate` depends on all of them, runs even when one of them fails, and exits non-zero unless each one succeeded. That is the WP0.5 exit gate. The list, the severity threshold, and the manual gates are in [`docs/release-gates.md`](docs/release-gates.md). `live-rig` does not set harness API keys. The full performance run is the manual `perf` workflow, not a pull-request job.

`release` jobs: `image-push` and `tag-bump`. They do not run on pull requests. `image-push` builds the api, gateway, console, and slot images and pushes the git SHA and `latest` to GHCR. That job's token is `contents: read` and `packages: write`. `tag-bump` does not create or move a version tag.

`.gitlab-ci.yml` is the same pipeline for GitLab CI: the same jobs and commands, including `iac` and `ci-gate`, plus image publish on the default branch and version tags. The job map is [`deploy/gitlab/PARITY-REPORT.md`](deploy/gitlab/PARITY-REPORT.md). GitLab.com does not run it until the repository is pushed to a GitLab project. That push is [`deploy/gitlab/MIRROR-RUNBOOK.md`](deploy/gitlab/MIRROR-RUNBOOK.md). This repository's GitHub Actions files are unchanged.

## Reports

Templates and the placement rule: [`docs/templates/README.md`](docs/templates/README.md).

Filled reports belong in the package directory. The WP0.5 rollup is `BUILD-REPORT.md` at the repository root. The scaffold test report is `TEST-REPORT.md`. The scaffold package report is the appendix in `BUILD-REPORT.md`.
