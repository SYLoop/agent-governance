# COMPLETION-REPORT

Package: services (control plane) and contracts/registry, contracts/policy, contracts/audit, contracts/spend
Component: WP0.5 component 2 — control plane core
Date: 2026-12-05
Commit: implementation `6d81d1702e243ec61d95bfb834a2f0bd4e73f206` on `wp05-control-plane-core`. The CI link below was added in a later docs commit.

## Design references

- `docs/design-agent-governance-product.md` §4.1 item 2 (control plane), §6 (data model), §7 (policy, audit, and admin APIs).
- The task: registry of tenants, endpoints, and harness instances; versioned policy with an evaluation API and push propagation metrics; hash-chained append-only audit with a verify routine that fails on tamper, plus JSONL/CSV export; tenant isolation that denies cross-tenant reads.
- `docs/design-unified-product-build.md` is the stack backlog. This component does not claim WP1–WP4. PostgreSQL row level security overlaps the WP4 "DB security" note and is not that work package.

## Status by design section

| Section | Status | What is true | What remains |
|---|---|---|---|
| §4.1.2 registry (tenant, user, endpoint, harness) | done | Tenants, users with the four console roles, endpoints, harness instances. `cursor` is stored as `grok`. | Enrolment tokens and mTLS are not here. |
| §4.1.2 versioned policy, assignment, push metrics | done | Immutable versions, dry-run `Evaluate`, assignment by tenant, user, team, or endpoint, push receipts, Prometheus push counter, propagation histogram, pending gauge. | The gauge is process-local. Team is a string, not a teams table. |
| §4.1.2 hash-chained audit, JSON/CSV export | done | Append-only trigger, SHA-256 chain, `Verify` fails after a tampered payload, JSONL and CSV include the proof. | SIEM webhook from the same sentence is not built. |
| §4.1.2 proposal → decision → result as one record | missing | `Append` accepts a JSON payload. | No tool-call table and no API that stores proposal, decision, and result as that record. |
| §6 tenants, users, machines, agent installations, policies, assignments, audit_log | done | Tables match those entities. Machines are `endpoints`. Installations are `harness_instances`. Versions and push receipts are extra tables. | Day partitioning is not implemented. |
| §6 mcp servers, sessions, tool calls, approvals, budgets, spend ledger, alerts | missing | `contracts/spend` names the events and the cap states. Budget JSON is stored on the policy document and not evaluated. | Those tables and the spend component. |
| §7 Policy API | done | Create, new version, get version, evaluate, assign, push, ack, propagation, effective assignment. | No console editor. |
| §7 Audit API search | partial | Filter by actor, action, target, and time. | Session, command class, and decision are not searchable columns. |
| §7 Audit API export and verify | partial | JSONL, CSV, chain head header, verify endpoint. | Webhook export. |
| §7 Endpoint channel | missing | `services/gateway` records push and ack through `Controller`. | No persistent mTLS channel, heartbeat stream, or kill switch. |
| §7 Admin API | partial | Users and roles, retention days stored on the tenant. | Enrolment tokens, retention enforcement, alert rules. |
| §7 Spend API | missing | Interface only, on purpose. | The spend-tracking component. |
| `contracts/inventory` report ingest | missing | The inventory component on main defines the report. This branch does not edit that module. | The control plane does not yet accept or reject `schema_version`, and it does not store MCP servers, toolsets, or findings. Harness rows are written through the registry API. |
| Tenant isolation (task, and §6 tenant_id) | done | Forced RLS plus `app.tenant_id`. Cross-tenant get, list, unfiltered count, and insert are denied in tests. HTTP mismatch is 403. | A superuser connection bypasses RLS. The app role is not a superuser; `Migrate` rejects one. |

## Evidence

Commands and numbers: `services/TEST-REPORT.md`. Schema: `services/store/schema.sql`. CI run `47581632991` on pull request #4, head `6d81d1702e243ec61d95bfb834a2f0bd4e73f206`, concluded `success`, including `ci-gate` and `integration-tests`: https://github.com/yansigit/agent-governance/actions/runs/47581632991.

## Honest negatives

Rows marked done still have the limits in the right-hand column. Propagation numbers are control-plane recording times on one Postgres, not a measured agent fleet. The header is not authentication. Nothing in this package encrypts disks or terminates TLS.
