# Serve Robotics Gap-Closure Plan (2026-12-05)

Source: Serve Robotics Sr. Site Reliability Engineer gap review (job 360194, audit PASS 4/5, packet held in gap-review). The user reviewed the 8 ideal gaps on 2026-12-05 and directed: gaps 2–7 are side-project work (several already in the unified build plan), and gap 8 gets a dedicated PoC built from current open-source robotics / IoT / edge simulation projects. Gap 1 (5+ years in-role) is the standing years gap — accepted, not project-fixable.

This plan maps every gap to a concrete build with an owner package, so the work lands as evidence (repos, reports, measured results), not as claims.

## Gap → build mapping

| # | Gap | Build | Package |
|---|---|---|---|
| 2 | GCP hands-on | GCP platform deployment (below) | WP4-GCP (expanded, see below) |
| 3 | GKE, Cloud Run, Cloud SQL, Pub/Sub, IAM | Same deployment, named services are the stack | WP4-GCP |
| 4 | Terragrunt | Terragrunt IaC migration | WP1a (already in the unified plan) |
| 5 | OpenTelemetry | OTel instrumentation package | WP3 (already in the unified plan) + Fleet Lab instruments with OTel from day one |
| 6 | Grafana IRM / PagerDuty / OpsGenie | Incident workflow in the Fleet Lab: alerts route to PagerDuty (free tier), incident timeline + postmortem template exercised in a live game-day | WP5 |
| 7 | Error budgets | SLO/error-budget system in the Fleet Lab: OpenSLO definitions, Pyrra dashboards, burn-rate alerts wired to the incident workflow | WP5 |
| 8 | Robotics / IoT / edge / device fleets | Fleet Reliability Lab (WP5) — the PoC below | WP5 |

## WP4-GCP — GCP platform deployment (expands the unified plan's "GCP mini")

Gate: starts only when the user creates a GCP project with billing attached (his step; no one else uses his cloud credentials). Budget discipline: free-tier-first, everything Terraform-managed, teardown script verified.

Scope:
- Terraform (reused by WP1a Terragrunt where sensible) provisioning: VPC, IAM (least-privilege service accounts, workload identity), GKE Autopilot cluster, Cloud Run service, Cloud SQL (PostgreSQL), Pub/Sub topics/subscriptions, Artifact Registry, Cloud Logging/Monitoring.
- Workload: the Fleet Lab's cloud side runs here — Pub/Sub ingests fleet telemetry, a Cloud Run API serves fleet state, Cloud SQL stores device registry/history, the observability stack runs on GKE. This makes the GCP services load-bearing, not a hello-world.
- Evidence: BUILD-REPORT with the resource inventory, IAM policy listing, and a teardown + rebuild-from-scratch timing.

## WP5 — Fleet Reliability Lab (new)

A self-hosted SRE lab for a simulated robot/edge fleet: real simulators for a few robots, a lightweight simulator for fleet scale, and a production-style reliability stack on top. Public portfolio repo under platform-labs (`fleet-reliability-lab/`), Docker-based per the standing build rules (shared services run once: PostgreSQL, Redis, MinIO, Traefik).

### Layer 1 — simulation
- High-fidelity: Gazebo Harmonic + ROS 2 Jazzy, a small warehouse world with 2–4 mobile robots (differential-drive, LiDAR + IMU plugins) running nav loops. Headless in containers. (Gazebo Classic is EOL since Jan 2025 — Harmonic only. Webots is the documented fallback if Gazebo proves too heavy in the container environment; Isaac Sim is excluded — it needs an RTX GPU the lab does not have.)
- Scale: a headless fleet simulator (Go or Python) generating 50–200 virtual edge devices publishing MQTT telemetry (position, battery, motor temp, error states) with variable network conditions (latency/loss profiles, dropouts, reconnect storms). Devices also accept commands (pause, reroute, OTA-style config push).

### Layer 2 — edge / fleet management
- MQTT broker: EMQX (open-source edition).
- Device management + digital twin: EdgeX Foundry device services for the virtual devices (registry, telemetry normalization); K3s as the edge runtime on simulated edge nodes. KubeEdge is the documented alternative if EdgeX integration stalls — pick one in the design note, do not build both.

### Layer 3 — reliability platform (this is the SRE evidence)
- Ingest: MQTT → Pub/Sub when WP4-GCP is live, else NATS/Kafka locally (same topic contract).
- Observability: OpenTelemetry Collector pipelines (traces/metrics/logs) from the fleet services and the API; Prometheus + Grafana dashboards (fleet health, per-device battery/error rates, ingest latency).
- SLOs and error budgets: OpenSLO definitions for the fleet API + telemetry ingest; Pyrra for SLO dashboards and multi-window burn-rate alerts.
- Incidents: burn-rate and device-failure alerts route to PagerDuty (free tier) with an escalation policy; Grafana IRM documented as the compared alternative. One scripted game-day: inject failures (kill 20% of devices, partition the broker, drain a robot battery), run the incident end to end, and publish the timeline + postmortem in the BUILD-REPORT.
- Failure injection is a first-class feature (chaos scripts), with runbooks for the top failure modes.

### Evidence standard (same as the other packages)
- BUILD-REPORT.md with: fleet scale actually run (robot count, virtual device count, telemetry msg/s sustained), SLO definitions + a real burn-down screenshot/export, the game-day incident timeline with PagerDuty incident ID, failure-injection results, and honest negatives.
- CI green; unit/integration tests for the simulator and ingest path; the sim-to-platform path covered by one e2e test.

## Sequencing

1. WP0 and WP0.5 (agent-governance product) stay the critical path — this plan does not displace them.
2. WP1a (Terragrunt) and WP3 (OTel) already sit in the unified order; the Fleet Lab consumes their outputs.
3. WP5 design note (simulator choice, EdgeX vs KubeEdge decision, topic contracts) can be drafted in parallel with WP0.5 wave 2; the build starts after WP0.5 wave 2 merges.
4. WP4-GCP waits on the user's GCP project; the Fleet Lab is built cloud-agnostic locally first, then its cloud side deploys to GCP when the gate opens.

## Claim boundary

Until WP5 ships with its BUILD-REPORT, the honest claim is "designed a fleet-reliability lab; Gazebo/ROS 2 and EdgeX selected from a researched comparison." After it ships: robotics/IoT/edge fleet operations backed at lab scale (simulated fleet), GCP services operated for a real deployed workload (once WP4-GCP lands), incident tooling and error budgets operated end to end in game-days. Production robotics-fleet experience is never claimed.
