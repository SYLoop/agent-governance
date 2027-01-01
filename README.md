# Agent Governance

[![License: AGPL-3.0](https://img.shields.io/badge/License-AGPL--3.0-blue.svg)](LICENSE)

Self-hosted control plane for coding-agent fleets: inventory on the developer machine, policy before a tool call runs, spend caps, and an audit trail that stays in the customer's network.

Product design: [`docs/design-agent-governance-product.md`](docs/design-agent-governance-product.md). Stack work packages: [`docs/design-unified-product-build.md`](docs/design-unified-product-build.md). Where those two disagree, the product design wins. This repository is `SYLoop/agent-governance`. `platform-labs` is the lab repo for WP0 only.

WP0.5 component 1 is the monorepo scaffold. Component 2 is the control plane in `services/`: registry, versioned policy, policy push, and the hash-chained audit log. Reports: `services/BUILD-REPORT.md`, `services/TEST-REPORT.md`, and `services/COMPLETION-REPORT.md`. Component 3 is endpoint inventory: `endpoint/agent/inventory` detects harnesses and MCP servers, and `contracts/inventory` is the report payload. Component 4 is pre-execution enforcement in `endpoint/agent/enforce`: each harness family's hook or plugin runs `governance-hook`, which evaluates the versioned policy before the tool call and records the decision on a hash chain. Reports: `endpoint/agent/enforce/BUILD-REPORT.md` and `endpoint/agent/enforce/TEST-REPORT.md`. Component 5 is the kill switch and redacted event stream: a tenant, endpoint, or harness-session kill propagates from the control plane to the endpoint agent, which stops the sessions it is tracking and blocks new ones at tenant and endpoint scope. Events are redacted on the endpoint before they are queued or sent. When `GOVERNANCE_KILL_FILE` points at the agent's `kill-block.json`, the hook denies a tool call that the kill covers, before policy. Reports: `services/gateway/BUILD-REPORT.md` and `services/gateway/TEST-REPORT.md`. Component 6 is spend tracking in `services/spend`. Reports: `services/spend/BUILD-REPORT.md` and `services/spend/TEST-REPORT.md`. The MCP allowlist and light model policy are in `services/policy`, with decision routes on `services/api`. Reports: `services/policy/BUILD-REPORT.md` and `services/policy/TEST-REPORT.md`. Component 8 is the console in `console/`: local sign-in and server-side RBAC over the control plane. Its kill-switch page is a separate in-memory control (tenant, user, or endpoint) and does not call the control-plane kill API. Reports: `console/BUILD-REPORT.md` and `console/TEST-REPORT.md`. Component 9 is the self-host install and endpoint enrolment: [`docs/quick-start.md`](docs/quick-start.md). Reports: `deploy/BUILD-REPORT.md` and `deploy/TEST-REPORT.md`. `deploy/install-endpoint.sh` enrols the machine and heartbeats. It does not register `governance-hook`, and it does not start the kill poller (`endpoint/agent/cmd/agent`). It ends with `endpoint-agent check`, which proves a registered hook blocks by policy and the poller runs, and warns when either is missing. Component 10 is the live-agent rig in `testrig/`: it enrols an endpoint and checks inventory, enforcement, the MCP allowlist, and the kill switch against Claude Code, OpenCode, Codex, the Grok Build TUI, and Antigravity. The kill switch signals the process recorded for the session. Reports: `testrig/BUILD-REPORT.md` and `testrig/TEST-REPORT.md`. The manual live command is in [`testrig/README.md`](testrig/README.md). Component 11 is the operator journey and the load generator in `acceptance/`. `bash acceptance/journeys/operator.sh` installs the stack and walks enrolment, inventory, policy push, a blocked tool call, the spend cap, an MCP deny, the kill switch, and the audit chain through the CLI, the HTTP API, and the console. `bash acceptance/perf/smoke.sh` is the short load run. The full run is the manual `perf` workflow (`bash acceptance/perf/run.sh full`). Reports: `acceptance/BUILD-REPORT.md` and `acceptance/TEST-REPORT.md`.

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

`deploy/install.sh` builds the images and does not push them. Image publication is the `release` workflow, which runs on `main` and on version tags, not on pull requests. The API image includes the MCP and model decision routes, the kill-switch and session-event routes, and the spend routes; the control plane migrates those tables on startup, including the PostgreSQL spend ledger. Spend tracking is a library in `services/spend`. This API process mounts that handler with PostgreSQL persistence through `spend.NewWithStore`; the in-memory ledger remains a fallback for tests and dev. The same handler can run as its own process; this compose file does not start one. The endpoint install does not start the kill poller. That process is `endpoint/agent/cmd/agent`, and it calls the API with `X-Tenant-ID` rather than the enrolment mTLS channel.

## MCP allowlist and model policy

A policy version may include `mcp` and `models`. Tool-call evaluation ignores both. A missing section is not an allow: the decision says `configured: false` and effect `unset`.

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
| `release` | `.github/workflows/release.yml` | After `ci` passes on a push to `main`, and tags `v*.*.*` |

`ci` jobs: `format` (`gofmt`), `lint` (golangci-lint), `unit-tests` (`make test`), `integration-tests` (Postgres 16, `make integration`), `install-e2e`, `e2e` (Playwright, `make e2e`), `live-rig` (credential-free harness rig, `make live-rig`, then a check that skipped model checks are not passes), `user-journeys` (`acceptance/journeys/operator.sh`), `perf-smoke` (`acceptance/perf/smoke.sh`), `secret-scan` (gitleaks), `supply-chain` (Syft SBOM, Grype, govulncheck, npm audit), and `gitguardian` (the GitGuardian check on pull requests). `ci-gate` depends on all of them, runs even when one of them fails, and exits non-zero unless each one succeeded. That is the WP0.5 exit gate. The list, the severity threshold, and the manual gates are in [`docs/release-gates.md`](docs/release-gates.md). `live-rig` does not set harness API keys. The full performance run is the manual `perf` workflow, not a pull-request job.

`release` has one job, `image-push`. It does not run on pull requests. After `ci` passes on a `main` commit it builds the api, gateway, console, and slot images once and pushes them to GHCR under the git SHA. `latest` moves only while that commit is the head of `main`. A version tag builds nothing: it adds the version to the images of the tagged commit, and fails if `main` never published them. When several commits wait, only the newest is published; rerun `release` for an older one before tagging it. The job's token is `contents: read` and `packages: write`. Version tags are cut by a person.

`.gitlab-ci.yml` is the same pipeline for GitLab CI: the same jobs and commands, including `iac` and `ci-gate`, plus image publish on the default branch and version tags. The job map is [`deploy/gitlab/PARITY-REPORT.md`](deploy/gitlab/PARITY-REPORT.md). GitLab.com does not run it until the repository is pushed to a GitLab project. That push is [`deploy/gitlab/MIRROR-RUNBOOK.md`](deploy/gitlab/MIRROR-RUNBOOK.md). This repository's GitHub Actions files are unchanged.

## License

Agent Governance is licensed under the [GNU Affero General Public License v3.0](LICENSE)
(AGPL-3.0-only).

If the AGPL does not fit your use — for example, offering Agent Governance as a hosted
service without publishing your modifications — a commercial license is
available. Contact <dev@sbyoon.com>.

The Agent Governance name and logo are trademarks of Seongbin Yoon and are not licensed
under the AGPL. Forks must use a different name.

Contributions are accepted under the [Contributor License Agreement](CLA.md).

## Reports

Templates and the placement rule: [`docs/templates/README.md`](docs/templates/README.md).

Filled reports belong in the package directory. The WP0.5 rollup is `BUILD-REPORT.md` at the repository root. The scaffold test report is `TEST-REPORT.md`. The scaffold package report is the appendix in `BUILD-REPORT.md`.
