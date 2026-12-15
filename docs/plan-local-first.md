# Agent Governance: re-scope and harden (plan, 2026-12-15)

Copied from the review folder on 2026-12-14 (plan dated 2026-12-15). This is the plan the branch `claude/local-first-pivot` follows.

Owner decision (2026-12-15): re-scope and improve the product ourselves, without developer interviews for now.
Inputs: two independent model reviews (DeepSeek v4.1 Flash, Muse Spark 1.3) and Jev's decision questions,
in this folder (reviews.json, jev.json), plus the supervisor's own reading of the repo.

## 1. What the reviews agree on

- The problem is real: runaway agent spend, destructive agent actions, and no record of "what did the agent
  do, and who approved it?".
- Today the repo is a broad demo, not an installable product:
  - `install-endpoint.sh` does not register `governance-hook` and does not start the kill poller.
  - The endpoint does not pull policy; the operator journey hand-writes the policy file.
  - The console kill page is a separate in-memory switch and does not call the control-plane kill API.
  - The spend ledger lives in API memory and is empty after a restart.
  - Tool-call evaluation ignores the MCP allowlist and the model rules.
  - No live run against a real harness; the kill test stops a synthetic process.
- The design claims more than is built ("one command", "remote kill in seconds", compliance readiness).
- Both models: pivot, 3/10. The gap a solo developer can own is narrow: a local-first endpoint pack, not a
  multi-tenant platform. Jev (which saw only the author's own competitor section): continue, adoption "maybe",
  not ready to publish (0.09).
- One review flagged the Cursor -> Grok Build mapping as an error. It is not: Cursor became Grok Build on
  2026-11-30 (SpaceX announcement). Keep `contracts/harness`.

## 2. What I add from my own reading (self-reflection)

- The work packages were shaped by resume keywords (EKS, Terragrunt, GitLab parity, Federation, operator,
  Bazel). That breadth is why reviewers read it as a portfolio piece, and it hid the unwired core path.
- Reports measured components in isolation (loopback perf, N=50 receipts) and presented them as product
  evidence. From now on a report says what is NOT wired as prominently as what works.
- Tests mock the harness. Hook payloads must come from the real harnesses (recorded fixtures), and at
  least one live run per supported harness has to exist before a feature is called done.
- Hooks are opt-in and a developer can remove them. Position the product honestly: a guardrail against
  accidents and an audit trail, not a security boundary against a hostile insider. Detect and record
  bypass (hook missing, ledger gaps) instead of claiming prevention.
- The job-hunt CV describes this project. Every change in scope must be reflected in facts.yaml
  (`proj.agent-governance`, `proj.agent-control-plane`) and never claimed before it is built and tested.

## 3. New scope: local-first first, thin team server second

Name stays "Agent Governance". Private repo, not published (owner, 2026-12-15).

### Phase 0: honesty pass (small, first)
- README and design: mark experimental; a "Works today / Not wired yet" table; remove unsupported claims.
- `docs/threat-model.md`: what a hook can and cannot stop, bypass paths, what is detected.
- Move out-of-scope work (EKS/Terragrunt, GitLab parity, Helm-first install, Federation, operator, Bazel,
  perf-at-scale narrative) under `labs/` or mark it frozen. Do not delete history.

### Phase 1: the local pack (the product core)
Harnesses, depth first: Claude Code and OpenCode. Then Codex CLI and Grok Build (formerly Cursor).
Antigravity stays detect-only.
1. `agov install` / `agov uninstall`: one command, idempotent; registers the hook for each detected
   harness, writes a default policy, starts nothing that needs a server.
2. Inventory: harnesses, MCP servers with a config hash; a changed tool list (rug pull) is flagged.
3. Pre-execution policy in the hook: destructive commands (rm -rf outside the workspace, terraform destroy,
   DROP/TRUNCATE, git push --force to protected branches, kubectl delete namespace, cloud delete calls),
   the MCP allowlist and the model rules, which are ignored today. Deny or hold, with a reason the agent sees.
4. Local tamper-evident ledger (hash chain, SQLite) with redaction before write; `agov log`, `agov verify`,
   `agov export` so the developer sees everything recorded.
5. Hold and approve: a held call waits for `agov approve <id>` (or a desktop/terminal prompt); the ledger
   links proposal -> decision -> approver identity -> result.
6. Spend: durable (SQLite), from what each harness actually reports (Claude Code OTel/usage, OpenCode
   session data); label estimates as estimates; warn at 80%, hold at 100%.
7. Local kill: stop the real harness process for a session and block new tool calls until cleared.
8. Bypass detection: a hook that disappears or a session with no ledger entries is recorded as a gap.

Done means: recorded real hook payloads as test fixtures for each harness, plus one live run per harness
(Claude Code and OpenCode at least) that shows a destructive call blocked before it runs, a held call
approved by a named user, the ledger record linking them, and a real process killed. Keys come from the
vault over stdin only; nothing secret in argv, logs or reports.

### Phase 2: thin team server (only after Phase 1 is done)
- Reuse `services/` single-tenant: PostgreSQL only (Redis and NATS optional, not required).
- The endpoint pulls policy over the same mTLS channel it enrols on; ledger and inventory upload.
- Approval queue with named approvers; the console kill calls the control-plane kill API (one auth path).
- Spend persisted server-side; restart test.

### Phase 3: one end-to-end acceptance script
install -> inventory -> blocked destructive call -> hold -> named approval -> ledger verify -> real kill ->
(team mode) the same through the server. Reports state what was measured, on what, and what is not covered.

## 4. Out of scope for now
Multi-tenant RBAC with five roles, Windows parity, model routing / LLM gateway, SIEM and evidence packs,
SSO/SCIM, hosted cloud, 10k-connection claims, Backstage.

## 5. Working rules for the build session
- Repo SYLoop/agent-governance stays private. No public page, demo, package or post (owner).
- Work on a branch (`claude/local-first-pivot`), small commits with tests; no merge to main and no PR
  unless the owner asks.
- All builds and tests in containers, not on the host (owner rule; see /root/.claude/CLAUDE.md).
- Secrets only through the vault helpers over stdin; never printed, never in argv.
- At the end of each phase: a short report of what works, what does not, and the facts.yaml lines that
  may change (proposed, not edited: the job-hunt supervisor updates facts.yaml with the owner).
