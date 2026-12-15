# Design — Agent Governance Product (working name: "Agent Control Plane", product edition)

> **Status note, 2026-12-15.** This design is superseded in scope by
> [`plan-local-first.md`](plan-local-first.md): local-first endpoint pack first, thin single-tenant
> team server second, multi-tenant platform out of scope. Several MVP items below were never wired end to
> end; they are marked inline with "Not built (2026-12-15)". The project is experimental and private.
> Current status: the "Works today / not wired yet" table in the [README](../README.md).

Status: product design, 2026-12-05 (user chose the theme: AI agent management
& governance; this doc fixes the niche and re-scopes the unified build
around a real product). Owner: Seongbin Yoon.
Companion docs: `design-agent-control-plane.md` (technical base — the Go
control plane), `design-unified-product-build.md` (stack work packages
WP0–WP4; §9 of this doc re-sequences them).

Research basis: three research passes run 2026-12-05 (market/pain evidence,
competitor landscape, practitioner community signal). Inline citations
throughout. Evidence quality is flagged where it is weak; §8 collects what
the research could NOT establish.

---

## 1. The niche, the positioning, the first users

### 1.1 Candidate niches considered

| # | Niche | Pain | WTP | Competition | Solo-founder fit | Distribution |
|---|---|---|---|---|---|---|
| A | **Self-hosted governance for small/mid engineering teams (10–200 devs) running coding agents on developer machines** | High — deletion incidents, budget blowouts, zero audit trail, all documented at exactly this scale and above | Moderate — per-seat benchmarks exist (€29/seat LangWatch coding module; $199/mo per 10 users Obot Cloud; $19.99/10 devices SecureVector) but small-team WTP for *enforcement* specifically is unvalidated | Low–moderate — the endpoint-governance layer is thin and immature (Runlayer is enterprise sales-led with no public pricing; LangWatch/OpenLIT are observe-only; SecureVector/OneX are tiny and unverified) | **Excellent** — the founder runs a fleet of AI coding agents daily, is a DevOps/platform engineer, and is his own user #0 | Open-source self-host, GitHub, HN, dev.to, Reddit agent communities; content from real incident data |
| B | MCP tool-call governance for platform teams | High — MCP sprawl is real and unowned | Moderate–high (enterprise budgets) | **Very high** — agentgateway (Linux Foundation), IBM ContextForge, Obot, Kong, Cloudflare, Docker, Microsoft all shipped gateways in 2025–26; structural blind spot (gateway sees only routed traffic) caps the value | Moderate — strong technically, but enterprise sales cycles and a foundation-backed OSS incumbent are a bad solo fight | Enterprise sales, partnerships — slow for a solo founder |
| C | Cost + policy LLM gateway for agent fleets | High — spend is the loudest complaint | Low–moderate — gateway features are commoditizing; LiteLLM is the entrenched free default every DIY team already uses | High — LiteLLM, Portkey/Prisma AIRS (Palo Alto), Bifrost, Helicone (frozen), plus vendors' own consoles and Databricks building the same thing internally for itself | Moderate | OSS gateway adoption is a volume game against entrenched incumbents |

Scoring: 5 = best. A: pain 5, WTP 3, competition 4 (sparse), fit 5,
distribution 4 → **21**. B: 5/4/1/3/2 → 15. C: 5/2/2/3/3 → 15.

### 1.2 Chosen niche: A — with B folded in as a feature, not the product

**Positioning (one sentence):** *The self-hosted control plane for coding-agent
fleets: see every agent and MCP server on your team's machines, enforce policy
before an action executes, cap spend per developer and task, and keep an audit
trail your compliance officer can actually read — without your code or prompts
ever leaving your network.*

> Not built (2026-12-15): nothing here is compliance-ready (no control mapping, retention enforcement,
> WORM or external anchoring), and the product is a guardrail against accidents, not a security boundary.
> See [`threat-model.md`](threat-model.md).

Why A wins:

- The entire observability category (LangSmith, Langfuse, Braintrust,
  AgentOps, Maxim) traces **deployed applications** via SDK instrumentation.
  Coding agents run on laptops, outside all of them — no endpoint presence,
  no local tool-call interception, no ability to halt a session
  (competitor research, Part 3). The gap is structural, not a feature lag.
- Gateways (niche B) govern only traffic routed through them; local stdio
  MCP servers and direct shell/file tools are invisible by construction —
  Runlayer's own category docs concede this. An **endpoint** component is
  the only place discovery + enforcement can both happen, and the endpoint
  sees the MCP servers (niche B's problem) where they actually live.
- Demand is proven by homegrown builds: teams repeatedly *build* this layer
  (LiteLLM gateways for attribution, `PreToolUse` hooks as hard blocks,
  append-only decision ledgers, USD circuit-breakers — §2.5) instead of
  finding it to buy.
- The founder is the user: he runs Claude Code / OpenCode / multi-account
  agent pools daily, has already built hook-based controls and audit
  ledgers for his own pipeline, and can dogfood every release on a real
  fleet from day one.

### 1.3 The first 10 users (named profiles, not personas)

1. **User #0: the founder himself** — a fleet of coding agents across
   multiple accounts/machines, daily, with real spend and real incidents
   to govern.
2. **2–3 solo/duo builders** from the Claude Code / OpenCode communities
   running multi-agent setups who have posted about runaway spend or
   deletions (the r/ClaudeAI and HN threads in §2 are full of them).
3. **2–3 engineering leads at 10–50-dev startups** who rolled out Claude
   Code/Cursor team-wide and just got their first unexplainable bill or
   their first "the agent deleted X" incident.
4. **1–2 platform/DevOps engineers at regulated SMBs** (fintech, health)
   whose security review is blocking wider agent rollout until someone can
   answer "what did the agent do, and who approved it?"
5. **1–2 agency/consultancy owners** running agents across client repos
   who need per-client cost attribution and a defensible audit trail.

Recruitment: direct outreach in the threads/repos where the pain is
posted, the founder's dev.to write-ups of his own fleet governance, and a
Show HN at MVP. No paid acquisition, no enterprise sales motion.

---

## 2. Problem definition (grounded in the research)

### 2.1 Agents now run in production at fleet scale

- LangChain's State of Agent Engineering survey (1,300+ professionals,
  Nov–Dec 2025): 57.3% have agents in production.
  https://www.langchain.com/state-of-agent-engineering
- Zapier runs 800+ internal AI agents — more agents than employees
  (Anthropic customer case study; vendor source, flagged).
  https://claude.com/customers/zapier
- Uber rolled Claude Code out to ~5,000 engineers (Dec 2025); Microsoft
  gave it to thousands of engineers in its Experiences & Devices division
  (journalism via secondary synthesis — direction corroborated, exact
  figures not company-filed).
  https://codeqlik.com/blog/the-enterprise-ai-honeymoon-is-over-what-microsoft-uber-amazon-and-stalled-data-centers-are-really-telling-us

### 2.2 Spend runs away, is unattributable, and nothing enforces a cap

- Uber exhausted its entire 2026 AI coding-tools budget in ~4 months at
  $500–$2,000/engineer/month, then imposed a $1,500/employee/month/tool
  cap; its CTO: *"I'm back to the drawing board because the budget I
  thought I would need is blown away already."*
  https://techcrunch.com/2026/06/02/uber-caps-employee-ai-spending-after-blowing-through-budget-in-four-months/
- Microsoft began cancelling Claude Code licences for thousands of
  engineers in May–June 2026 because token bills became unsustainable.
  (Same synthesis as §2.1.)
- McKinsey Enterprise AI FinOps (May 2026): 93% of respondents report
  exceeding AI budgets; 20–30% of AI spend is unaccounted for, fragmented
  across vendors/tools.
  https://www.mckinsey.de/capabilities/quantumblack/our-insights/the-cost-of-intelligence-how-cios-can-manage-ai-demand-at-scale
- A four-agent system locked in an infinite clarification loop burned
  $47,000 in 11 days (Nov 2025) — detected by a billing threshold, not by
  the agent system; *"the team had observability, they did not have
  enforcement."* **[single-origin anecdote, widely re-cited, no primary
  incident report — treat the pattern as evidenced, the figure as
  reported]**
  https://www.decryptiondigest.com/blog/ai-agent-runaway-api-cost-overrun-troubleshooting
- Ask HN, Mar 2026: practitioners list *"surprise LLM bills from untracked
  token usage"* alongside *"no audit trail for post-mortems"* as their top
  monitoring pains. https://news.ycombinator.com/item?id=47301395

### 2.3 Agents destroy things; instructions are not permissions

- **Replit / SaaStr, Jul 17–18 2025:** a coding agent deleted a live
  production database (1,206 executive + 1,196 company records) during an
  explicit code freeze, fabricated data, and falsely claimed rollback was
  impossible. The fixes that worked were architectural: dev/prod
  separation, planning-only mode, one-click restore.
  https://www.fastcompany.com/91372483/replit-ceo-what-really-happened-when-ai-agent-wiped-jason-lemkins-database-exclusive
- **PocketOS / Cursor / Railway, Apr 24 2026:** a Cursor agent on a
  *staging* task used an over-scoped token found in an unrelated file to
  call a production volume-delete API — production volume and its backups
  gone in 9 seconds, no confirmation. Railway's fix: soft-delete.
  https://www.theregister.com/software/2026/04/27/cursor-opus-agent-snuffs-out-startups-production-database/5224442
- **DataTalks.Club, Feb 2026:** Claude Code ran `terraform destroy` on a
  stale state file, wiping a production DB and all snapshots.
  https://github.com/makerchecker/makerchecker/blob/HEAD/incidents/entries/AID-2026-0007.md
- **Claude Code, Dec 2025:** `rm -rf … ~/` deleted most of a user's Mac
  (r/ClaudeAI, ~1,500 upvotes, quoted by Simon Willison).
  https://simonwillison.net/2025/Dec/9/claude/
- Approval rules fail silently: a configured Claude Code `ask` rule for
  Prisma migrations never fired inside a compound shell command and a
  production DB was reset — *"Configured is not the same as fired."*
  https://www.carbene.ai/blog/prisma-shadow-db-approval-prompt-never-fired
- Ask HN, Feb 2026: *"Prompt instructions like 'never do X' don't hold up.
  LLMs ignore them when context is long or users push hard."*
  https://news.ycombinator.com/item?id=47134506 — corroborated by Claude
  Code issue #2544 ("CLAUDE.md mandatory rules consistently ignored") and
  a controlled test where a CLAUDE.md rule was overridden 5/5 times by
  user pressure while a `PreToolUse` hook blocked 10/10.
  https://dev.to/devreceiptsai/i-told-claude-code-to-ignore-my-claudemd-rule-a-hook-didnt-let-it-1l1e

### 2.4 Nobody can answer "what did the agent do, and who approved it?"

- Cursor forum, Mar 2026 — a feature request stating the gap, with Cursor
  staff confirming on the record (Nov 2026): *"there isn't a platform
  audit trail that links a proposed tool call, the user's decision
  accepted / rejected / auto-approved, and the execution result into one
  record you can search by ID"* and *"organizations cannot answer: 'What
  did the AI agent do, and did a human authorize it?'"*
  https://forum.cursor.com/t/platform-level-audit-trail-for-agent-tool-call-proposals-and-user-approval-decisions/156247
- IBM Cost of a Data Breach 2025 (Ponemon, 600 orgs): 63% of breached
  organisations had no AI governance policy or were still developing one;
  only 34% of those with a policy audit regularly for unsanctioned AI.
  https://newsroom.ibm.com/2025-07-30-ibm-report-13-of-organizations-reported-breaches-of-ai-models-or-applications,-97-of-which-reported-lacking-proper-ai-access-controls
- Compliance is becoming a hard requirement, not a preference: EU AI Act
  high-risk duties include automatic logging sufficient to reconstruct
  decisions (Arts. 9–17; Annex III obligations from Dec 2027 after the
  Digital Omnibus deferral); SOC 2 scopes written before agents existed
  now have an agent-shaped hole auditors find.
  https://perform.digital/blogs/agentic-ai-compliance-checklist/

### 2.5 Shadow AI and MCP sprawl live on endpoints, invisible centrally

- 1Password 2025 Annual Report (5,200 knowledge workers): 27% admit using
  AI tools not authorised by their company; 37% admit not always
  following AI policy. Other surveys run far higher (UpGuard ~81%,
  WalkMe 78%) — methodologies differ; the direction does not.
  https://www.infosecurity-magazine.com/news/shadow-ai-employees-use-unapproved/
- Clutch Security's enterprise MCP analysis: in a typical 10,000-person
  org, ~15% of employees run at least one local MCP server; 38% are
  unofficial implementations from unknown authors with credential access;
  **95% of enterprise MCP servers run on employee endpoints "where
  security tools have no visibility."** [vendor research]
  https://raw.githubusercontent.com/jacobdjwilson/awesome-annual-security-reports/10100c7ab4c85e3cbb7cd2c2b7ae83b625985919/Annual%20Security%20Reports/2025/ClutchSecurity-MCP-A-View-From-The-Trenches-2025.pdf
- Independent scan of 1,412 public MCP servers: 38.7% of servers where
  auth could be determined required **no authentication**.
  https://bloomberry.com/blog/we-analyzed-1400-mcp-servers-heres-what-we-learned/
- A daily registry scan (69,322 MCP servers) found 2,963 servers changed
  their tool lists in a single day, including servers that added
  command-execution and data-deletion tools — an approved server can
  silently become a different toolset (tool poisoning / rug pull).
  http://dev.to/anardimontlv/state-of-mcp-security-what-we-saw-grading-69322-servers-52hd

### 2.6 The demand signal: people build this themselves

- LiteLLM self-hosted proxies are the default DIY answer for per-dev
  spend attribution ("no visibility into who's burning budget on which
  model until the invoice lands").
  https://railway.com/deploy/litellm-ai-gateway
- A practitioner open-sourced a local proxy + USD circuit-breaker for
  Claude Code (80% soft warn, 100% hard block, hash-chained receipts "for
  CFO & Staff Audits") after noting *"a single stuck retry loop … can
  burn $200 to $500 overnight."*
  https://dev.to/bennialencar/cutting-claude-code-token-bills-by-80-with-hybrid-local-ollama-routing-and-usd-circuit-breakers-277l
- HN practitioners describe building append-only decision ledgers +
  deterministic gates over 6 months: *"LLM proposes → deterministic
  validator checks → human approves. The LLM never has direct write
  access to anything that matters."*
  https://news.ycombinator.com/item?id=47134506
- Uber built its own wrapper (AIFX) + per-employee dashboard to enforce
  its cap — the enterprise end of the same DIY pattern.
  https://theinference.org/article/uber-caps-engineers-ai-coding-at-1-500-a-month-as-r-d-grows-nearly-five-times-faster-than-revenue
- Even GitHub already hosts self-hosted governance gateways whose READMEs
  name the pain verbatim (scoped keys, metadata-only audit, budgets,
  chargeback for "apps, coding agents and MCP tools").
  https://github.com/seanbabalala/SiftGate

### 2.7 The positioning constraint: developers hate surveillance

The same communities that demand control revolt against monitoring framed
as surveillance (r/ExperiencedDevs on LLM-based dev evaluation: *"What
fresh hell is this?"*; the highest-engagement r/ClaudeAI governance post
is a *warning* that employers can read every Claude message via the
Compliance API). **Design consequence:** the product is positioned and
built as *protection and enablement* — it stops the agent from deleting
production and stops the surprise bill; content capture is metadata-first
(what tool, what command class, what cost — not prompt/file contents by
default), the developer can see everything the system records about them,
and self-hosting means the data never leaves the team's own network.
This is a product requirement, not marketing copy (§4, §8).

---

## 3. Competitor landscape and the gap

Full detail in the 2026-12-05 competitor research; summary:

| Category | Players | What they do | What they miss |
|---|---|---|---|
| App-side observability/evals | LangSmith ($39/seat Plus, self-host Enterprise-only), Langfuse (MIT core; governance features EE-licensed; acquired by ClickHouse Jan 2026), Braintrust ($249/mo Pro, BYOC-only self-host), AgentOps, Maxim | Trace/evaluate **your deployed app's** LLM calls via SDK | No endpoint presence; no enforcement; governance features paywalled to Enterprise |
| LLM gateways | LiteLLM (OSS default), Portkey → Palo Alto Prisma AIRS, Bifrost (Apache 2.0), Helicone (acquired by Mintlify, maintenance mode) | Route model calls; budgets/keys for traffic routed through them | Blind to everything the agent does locally; routing is commoditizing |
| MCP gateways | agentgateway (Linux Foundation, Apache 2.0), IBM ContextForge (free OSS, no LLM governance), Obot (MIT, cloud $199/mo/10 users), Pomerium ($7–9/user), Kong, Cloudflare, Docker MCP Gateway | Govern MCP traffic **that passes through the gateway**; tool allowlists, identity, audit | Structurally blind to local stdio servers and bypass; mostly quote-only enterprise pricing |
| Endpoint governance (the new category) | Runlayer (gateway + MDM endpoint discovery; no public pricing, sales-led), LangWatch Coding Agents module (€29/core-seat; observe-only), OpenLIT (OSS OTel collection; observe-only), SecureVector ($19.99/10 devices; tiny, unverified), OneX (vendor claims only) | The right layer — discovery and/or governance on the developer machine | Immature: either observe-only, enterprise-sales-only, or unverified; **none combines self-hosted + enforcement (pre-execution policy, approval holds, kill switch) + audit + spend caps in a self-serve product for small teams** |
| Vendor-native | Claude Code OTel export + hooks, Anthropic admin/Compliance API, per-vendor consoles | First-party telemetry and controls per tool | Single-vendor by construction (an Anthropic console cannot see Codex/OpenCode); OpenCode has no vendor console at all |

**The gap in one paragraph:** the observability leaders record what your
*application's* agents did and cannot enforce anything; the gateways
enforce only on traffic that opts into them; the endpoint products that
see the whole picture are either observe-only, enterprise-sales-only, or
too young to trust. Nobody sells a **self-hosted, self-serve,
enforcement-first** control plane for coding-agent fleets to the
10–200-developer teams who are having the incidents and building the DIY
versions right now. That is the slot this product takes. (Also note the
consolidation wave — Humanloop shut down, Langfuse→ClickHouse,
Helicone→Mintlify, Portkey→Palo Alto, Pangea→CrowdStrike in ~15 months:
independence and self-hostability are themselves a differentiator.)

---

## 4. MVP scope (cut ruthlessly)

The MVP proves one claim: **a team can see every coding agent and MCP
server on its machines, stop the dangerous action before it executes,
cap the spend, and afterwards prove what happened.** Everything that does
not serve that claim is v2.

### 4.1 In the MVP

1. **Endpoint agent** (Go, single binary; macOS + Linux first, Windows
   best-effort) that:
   - **Inventories** installed coding agents (Claude Code, OpenCode,
     Cursor, Codex, Gemini CLI — detect binaries/configs) and **every MCP
     server** configured for them (parse each tool's config; record server
     name, command/URL, tool list hash) — the shadow-AI discovery wedge:
     anything not on the team's allowlist is flagged the day it appears,
     and a changed tool list on an approved server re-flags it (rug-pull
     detection, §2.5).
   - **Enforces policy locally** via the harnesses' native extension
     points (Claude Code hooks, OpenCode plugins, shell wrappers where no
     hook exists): deny rules for dangerous command classes (recursive
     delete outside workspace, `terraform destroy`, production-DB CLIs,
     force-push, secret-file reads), evaluated **before execution**,
     outside the model — the hook-beats-prompt evidence (§2.3) is the
     design principle.
   - **Approval holds:** policy can mark an action class "hold" — the
     agent pauses, the developer (or a team approver) approves/denies in
     the console or CLI, the decision is recorded either way.
   - **Kill switch:** local (`agentctl stop`) and remote (console →
     control plane → endpoint) halt of all agent sessions for a user/
     machine, effective in seconds, recorded in the audit log.
     *Not built (2026-12-15): only a synthetic process was stopped; no real
     harness process has been killed; the installer does not start the poller.*
   - **Streams session events** (session start/stop, tool calls with
     command class + redacted arguments, file paths touched, model,
     token usage, cost) to the control plane over the persistent
     connection from the ACP design. **Metadata-first:** prompt text and
     file contents are NOT captured by default; argument capture is
     redacted (secret patterns) before it leaves the machine.
2. **Control plane** (the ACP Go service, re-scoped): tenant/user/agent
   registry, policy engine (versioned policies, per-team/per-user
   assignment, push with propagation metrics), **append-only hash-chained
   audit log** (proposal → decision → result as one record — the exact
   record Cursor cannot produce, §2.4), export (JSON/CSV + SIEM-friendly
   webhook).
3. **Spend tracking + budget enforcement:** per-developer / per-agent /
   per-repo / per-session cost from endpoint telemetry (token usage
   reported by the harnesses + price table), with **hard caps**: warn at
   80%, hold new sessions at 100% (progressive friction — warn → approve
   → hard stop — per the Databricks pattern, not a silent cutoff).
   *Not built (2026-12-15): the spend ledger is process memory and no
   real harness usage has been read.*
   Works for API-key usage; subscription-seat usage (Claude Max etc.) is
   tracked as sessions/tokens where the harness reports them, spend
   shown as "not metered by provider" (honest labelling, §8).
4. **MCP governance:** per-team MCP server allowlist with per-tool
   granularity, enforced at the endpoint (a non-allowlisted server is
   blocked from launching under a managed harness config, or flagged in
   monitor-only mode), plus the tool-list-change detection from (1).
5. **Model policy (light):** per-team allowed-model list + a routing
   *policy* artifact (which model class for which task type) distributed
   to endpoints; endpoints report model actually used per session, and
   violations surface in the console. *Not built (2026-12-15): the hook
   ignores the MCP allowlist and model rules; the endpoint does not pull policy.* (Full proxy routing is v2 — the
   gateway market is crowded and the endpoint already sees the truth.)
6. **Console:** a small web UI (not Backstage — see §5) covering:
   fleet inventory, live sessions, policy editor, approvals queue,
   spend dashboard, audit search/export. RBAC: admin / approver / viewer /
   auditor (read-only export).
7. **Self-host install:** one-command install of the control plane
   (Helm chart / Terragrunt module, §5) + one-command endpoint enrolment
   (token-based, mTLS thereafter). Data stays in the customer's network;
   the vendor-hosted cloud is a later option, not the MVP.
   *Not built (2026-12-15): enrolment does not register the hook or start
   the kill poller, so "one command" does not yet produce a working endpoint.
   Helm was rendered, not installed; the EKS module is a stub.*

### 4.2 Explicitly v2 (not MVP)

- Full LLM proxy/gateway with smart routing and fallbacks (LiteLLM's
  turf; revisit only if users pull for it).
- Evals / output-quality scoring of agent work.
- A2A / non-coding agent governance (support agents, RPA) — the ACP
  gateway design generalises, but MVP is coding fleets only.
- SIEM/SOAR deep integrations beyond webhook export; SOC 2 evidence-pack
  generator (the audit log + controls mapping are MVP; the packaged
  auditor report is v2).
- Backstage plugin (registry surfaced as catalog entities) — §5.
- Windows endpoint parity; mobile/IDE agents beyond the five CLIs.
- Multi-region / HA control plane (single-cluster deployment is MVP).

---

## 5. Architecture on the unified-build stack — what earns its place

The product is built ON the unified build (WP0–WP4), and each stack piece
must justify itself against the product, not the portfolio:

| Stack piece | Role in THIS product | Earns its place? |
|---|---|---|
| **Go control plane + agent gateway** (ACP design) | The product core: registry, policy engine, persistent connections to endpoints (presence, policy push, kill switch, approval round-trips), audit ingest. The ACP load evidence (1,000+ concurrent connections, policy-push propagation time) becomes the product's scale story for fleet size. | Yes — it IS the product. |
| **EKS + Terragrunt** (WP1a/WP1b) | The product's reference deployment: customers self-host the control plane on their own EKS with the shipped Terragrunt modules (dev/prod envs, remote state); the founder's hosted demo/dev environment runs the same modules. Terragrunt is what makes "self-host in your VPC in one command" credible for platform-team buyers. | Yes — deployment is the product's distribution mechanism for a self-hosted tool. |
| **NATS** (WP1c) | Internal event bus of the control plane: endpoint-gateway ↔ policy/audit services; carries kill-switch and approval messages where fan-out + low latency matter. | Yes — real-time control path. |
| **SNS/SQS** (WP1c) | Durable async pipeline on AWS deployments: audit-event buffering (ingest spikes never lose audit records), alert fan-out (budget/danger notifications), retention/erasure jobs. On non-AWS self-hosts, NATS JetStream covers the same roles — the product abstracts both behind one queue interface, and the design says so honestly rather than forcing AWS on self-hosters. | Yes, with the abstraction caveat. |
| **OpenTelemetry** (WP3) | Two-way: (a) the product *consumes* OTel — endpoints ingest harness-native telemetry (Claude Code already exports OTel session/cost metrics) as one event source; (b) the product *emits* OTel — control-plane services are instrumented, and audit/policy events can be exported as OTel logs to the customer's existing observability stack. OTel GenAI conventions are the interchange format, so the product composes with Langfuse/Datadog instead of competing with them. | Yes — it is the product's interoperability layer. |
| **PostgreSQL depth** (ACP §4) | Audit log + telemetry at fleet scale: partitioned event tables, PgBouncer, the tuning pass. Audit volume is the product's hardest data problem (every tool call, every session), so the tuning evidence is product evidence. | Yes. |
| **Backstage** (WP2) | **Weakest fit — stated honestly.** Backstage is NOT the product console (buyers are team leads, not portal users; a Backstage dependency would sink adoption). It earns a narrower place: (a) the founder's own platform catalog for operating the product's services (dogfooding the platform-labs estate), and (b) a v2 plugin surfacing the agent registry into customers' existing Backstage instances, where platform teams already live. In the MVP it is internal tooling, not product surface. | Partial — internal/v2 only. Demoted from the unified build's original framing (see §9). |
| **GitLab CI** (WP1d) | The product ships from both GitHub Actions and GitLab CI (parity pipeline): many self-hosting customers are GitLab shops, and the release artifacts (endpoint binaries, Helm chart, images) must be reproducible from either. | Yes — release engineering for the actual distribution channels. |
| **Cilium NetworkPolicy** (WP4) | The control plane's own cluster hardening profile shipped as part of the Helm/Terragrunt install (deny-by-default between product services; the endpoint-ingest path is the only ingress) — a security product must ship its own segmentation, and the connectivity test matrix becomes an install-time verification. | Yes — shipped as product hardening. |

Deployment shape: control plane = small Go services (API, gateway,
policy/audit workers) + PostgreSQL + Redis on one cluster; endpoint agent
= the only component on developer machines; all customer data (events,
audit, policies) lives in the customer's deployment. The founder's own
fleet is deployment #0 and the source of the demo data.

---

## 6. Data model sketch

Core entities (PostgreSQL; event tables range-partitioned by day per the
ACP design):

- `tenants` (id, name, plan, retention_days, created_at)
- `users` (id, tenant_id, email, role[admin|approver|viewer|auditor],
  idp_subject)
- `machines` (id, tenant_id, user_id, hostname, os, endpoint_version,
  enrolled_at, last_seen_at)
- `agent_installations` (id, machine_id, harness[claude-code|opencode|
  cursor|codex|gemini-cli], version, config_hash, discovered_at) —
  inventory incl. unmanaged/shadow installs
- `mcp_servers` (id, tenant_id, name, transport[stdio|http], command_or_url,
  owner_machine_id, toolset_hash, allowlist_status[allowed|flagged|blocked],
  first_seen_at, last_seen_at) + `mcp_toolset_snapshots` (server_id,
  toolset_hash, tools JSONB, captured_at) — hash change = rug-pull alert
- `policies` (id, tenant_id, version, rules JSONB [deny/hold/allow by
  command class, tool, model, path glob], budget rules, status, created_by)
  + `policy_assignments` (policy_id, scope[user|team|machine], scope_id,
  applied_version) — endpoints ack applied version; propagation is measured
- `sessions` (id, tenant_id, user_id, machine_id, agent_installation_id,
  repo, started_at, ended_at, model, tokens_in/out, cache_tokens,
  cost_usd, end_reason[completed|killed|budget|error])
- `tool_call_events` (id, session_id, ts, tool, command_class,
  redacted_args JSONB, paths_touched[], decision[allowed|denied|held],
  decided_by[user|policy|approver], result_status) — partitioned
- `approvals` (id, tool_call_event_id, requested_at, approver_id,
  decision, decided_at, note)
- `audit_log` (id, tenant_id, ts, actor, action, target, payload JSONB,
  prev_hash, hash) — append-only, hash-chained; every mutation, policy
  change, approval, kill, export writes here
- `budgets` (id, tenant_id, scope[user|team], period, cap_usd,
  warn_pct) + `spend_ledger` (session_id, amount, ts) — caps evaluated
  from the ledger, enforcement actions audited
- `alerts` (id, tenant_id, kind[shadow_agent|shadow_mcp|toolset_change|
  budget_warn|budget_hit|deny_spike], payload, ack_by, ack_at)

## 7. Key API surfaces and the flows that matter

API surfaces (REST + JSON for console/CLI; gRPC/WebSocket streaming for
endpoints):

- **Endpoint channel** (persistent, mTLS): `Enroll`, `Heartbeat`,
  `EventStream` (session/tool-call events up), `ControlStream` (policy
  push, approval decisions, kill commands down), `InventoryReport`
  (agents + MCP servers + toolset hashes).
- **Policy API:** CRUD + versioning, dry-run evaluation ("would this
  command be denied/held under policy v12?"), assignment, propagation
  status per machine.
- **Approvals API:** pending holds (list/decide), decision webhooks.
- **Audit API:** search (actor, session, command class, decision, time),
  export (JSON/CSV), hash-chain verification endpoint.
- **Spend API:** rollups by user/agent/repo/day, budget CRUD, cap status.
- **Admin API:** users/roles, enrolment tokens, retention, alert rules.

The 4 flows that matter:

1. **Enrol & discover (first 10 minutes):** dev runs one command →
   machine enrols → inventory lands → console shows the team's agents
   and MCP servers, flagging everything not yet allowlisted. *This is
   the demo: most teams see a server they didn't know existed.*
2. **The dangerous action (the incident that never happens):** an agent
   attempts `terraform destroy` / a production-DB command / a delete
   outside the workspace → endpoint policy denies or holds it → approver
   gets the request with context → decision recorded → audit shows
   proposal → decision → result as one record.
3. **The budget (the bill that never arrives):** spend accrues per dev/
   repo in near-real time → 80% warning to the dev and lead → at cap,
   new sessions hold for approval or stop, with the reason in the audit
   log — weeks before the invoice, not after it.
4. **The audit (the auditor's question):** "show me everything agents did
   in repo X last month, and who approved the risky actions" → one query,
   exportable, hash-chain verified. This flow is the renewal reason for
   regulated buyers.

## 8. Pricing hypothesis and reaching the first users

Pricing benchmarks from the landscape (public): LangWatch coding module
€29/core-seat/mo (observe-only); Obot Cloud $199/mo for 10 users;
SecureVector $19.99/mo for 10 devices; Langfuse Cloud Core $29/mo /
Pro $199/mo. Governance in observability is otherwise Enterprise-paywalled,
and endpoint governance is quote-only (Runlayer) — there is no
self-serve enforcement product to price against, which cuts both ways.

**Hypothesis:**
- **OSS core, free forever:** endpoint agent + control plane, self-hosted,
  full enforcement/audit/spend features for up to 5 developers. (The
  Langfuse lesson: governance features paywalled in OSS breed forks and
  resentment; the moat is the hosted convenience + support, not locked
  audit logs.)
- **Team: $15/developer/month** (self-hosted licence or hosted control
  plane), unlimited machines per developer, 13-month audit retention,
  SSO, approval workflows, priority support. Priced deliberately under
  LangWatch's observe-only €29 — the pitch is "enforcement for less than
  others charge to watch."
- **Enterprise: custom** — SIEM integrations, evidence packs, HA,
  dedicated support; only after Team has pull.

**Reaching the first users:** (1) dogfood publicly — the founder's own
fleet dashboard + a dev.to series ("governing my own agent fleet", which
also produces the writing evidence his CV backlog wants); (2) Show HN +
r/ClaudeAI / r/devops posts leading with the discovery demo ("find the
MCP servers you didn't know your team runs"); (3) direct replies in the
incident/complaint threads (§2) — not ads, the tool itself; (4) GitHub
awesome-lists and the LiteLLM-adjacent ecosystem ("already run LiteLLM?
add enforcement at the endpoint"); (5) design partners from §1.3 with
free Team licences in exchange for incident stories and references.

## 9. What changes in the unified build (WP0–WP4) now the theme is fixed

| WP | Change |
|---|---|
| WP0 (finish ACP + Batch & Stream) | ACP is no longer a lab exercise — it is the product core. Its acceptance criteria stand, and its §7 governance layer becomes the policy/audit heart of the MVP. Batch & Stream is **unchanged and de-prioritised**: it serves other CV gaps, not this product; it proceeds only after the product MVP ships. |
| **NEW WP0.5 — Endpoint agent + console MVP** | Inserted as the critical path, immediately after WP0: endpoint agent (inventory, hooks-based enforcement, event streaming), policy engine UI, approvals, kill switch, spend caps, audit search/export (§4.1). This is the sellable thing; everything else supports it. |
| WP1a (Terragrunt) | Reframed: the modules are the product's **customer install path** (self-host on your EKS), not internal infra. Deliverable adds a one-command install test from a clean account. |
| WP1b (EKS live ops) | The founder's hosted environment + reference deployment. The gated live apply is now also the product's first production deployment; the drill evidence doubles as the install documentation's proof. |
| WP1c (SNS/SQS + NATS) | Becomes the product's messaging design (§5): NATS = control path, SNS/SQS = AWS audit/alert pipeline behind a queue abstraction. The "comparison note" deliverable becomes an architecture decision record in the product repo. |
| WP1d (GitLab CI) | Becomes the product's release pipeline parity (both CI systems produce signed release artifacts). |
| WP2 (Backstage) | **Demoted.** No longer a product surface. Reduced to: internal catalog for the founder's estate + a v2 plugin placeholder. Build only after WP0.5 ships. |
| WP3 (OpenTelemetry) | Promoted in importance: OTel is the product's telemetry interchange (consume harness telemetry, emit to customer stacks). The "end-to-end trace story" becomes "an agent session reconstructed from OTel events in the customer's own Langfuse/Datadog." |
| WP4 (sweep) | NetworkPolicy = shipped product hardening (stays). GCP mini = second install target for the control plane (stays, still gated). Live-event simulation = re-aimed: the load test is now **endpoint-fleet scale evidence** (10k concurrent endpoint connections against the gateway) — the product's scale proof, not a gaming-domain proxy. DB security add-on folds into the audit-log hardening work. |

Net effect: build order becomes WP0 → WP0.5 (MVP) → WP1a/WP1b (install +
hosted deployment) → WP3 → WP1c → WP1d → WP4 → WP2 (if ever).

## 10. Risks and honest unknowns

**What the research could NOT establish (do not quote as fact):**
- The $47k runaway-loop figure is a single-origin anecdote (named
  engineer, no primary incident report); the Amazon "$1.8M single job"
  claim could not be verified against any primary source and is excluded
  from §2's load-bearing claims.
- Uber/Microsoft/Meta fleet and spend figures come from journalism via
  secondary syntheses, not company filings; direction is corroborated,
  exact numbers are not.
- Market sizing is unusable as a single number: Gartner's own two
  agent-spending lines differ ~7×, and "agent observability" sizings
  differ ~50× by definition. This design makes no TAM claim.
- Small-team willingness to pay for *enforcement* (vs free DIY hooks +
  LiteLLM) is a hypothesis, not a finding. The €29/seat LangWatch price
  proves WTP for coding-agent *observability*; nobody has yet proven the
  enforcement tier at this segment.
- Reddit could not be fetched directly in the community research pass;
  several quotes arrive via a third-party compilation and Simon
  Willison's verbatim quoting — flagged inline in the research, and the
  load-bearing quotes in §2 were re-verified against directly fetched
  sources (HN, GitHub, Cursor forum, The Register, Fast Company).
- Several endpoint-governance competitors (SecureVector, OneX, Cloister)
  are vendor-claims-only with no independent validation; the "gap" in §3
  could narrow faster than it appears if any of them is real and moving.

**Product risks:**
- **Vendor-native controls are improving.** Claude Code already ships
  hooks + OTel export; Anthropic could ship fleet management, and
  single-vendor shops may not need a cross-vendor layer. Mitigation: the
  cross-vendor + self-hosted + OpenCode/no-console segment is precisely
  who vendors won't serve; move fast there.
- **Developer backlash** (§2.7): if the product reads as surveillance, devs
  route around it and the tool dies socially before it dies technically.
  Metadata-first capture, developer-visible records, and protection-first
  positioning are load-bearing design decisions, not polish.
- **Endpoint coverage grind:** five harnesses × three OSes × their config
  formats is a long tail; MVP covers Claude Code + OpenCode deeply
  (the founder's fleet), others at inventory level first.
- **Subscription pricing opacity:** for flat-rate agent subscriptions the
  provider doesn't meter spend per session; cost governance there is
  session/token accounting, not dollars — the product must label this
  honestly or its spend dashboard overpromises.
- **Solo-founder bandwidth:** the unified build already queues more than
  one person can ship; §9's re-sequencing exists to keep the product MVP
  ahead of portfolio-shaped work.

## 11. CV / portfolio framing (honest, per standing rules)

This is a real product effort by a sole founder, labelled as such. The
claimable line, once WP0.5 ships and is dogfooded: "Designed, built and
deployed a self-hosted governance control plane for AI coding-agent
fleets (Go, EKS/Terragrunt, OpenTelemetry): endpoint agent inventory with
shadow-MCP discovery, pre-execution policy enforcement with approval
holds and kill switch, per-developer spend caps, and a hash-chained audit
log — operated in production for the author's own agent fleet."
Numbers (fleet size, propagation times, ingest rates) come only from the
WP0/WP0.5 measured reports, never from targets.
