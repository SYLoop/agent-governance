# BUILD-REPORT

Package: deploy (compose, Helm, images, install scripts) plus the enrolment path in services/gateway, services/api, services/store, contracts/enrolment, and endpoint/agent
Component: WP0.5 component 9 — one-command self-host install and endpoint enrolment
Date: 2026-12-06
Commit: enrolment `c1cdd63df98d978d81465b6298a4310dea50aea6`. Install packaging `da3789de88106a079d76a3d59c6fc1918205e60f`. Both are on `wp05-install`. The CI links below are from the run of `da3789d`.

## What was built

A self-host install of the control plane that is already on main, and enrolment that turns a one-time token into mTLS.

`deploy/install.sh` writes passwords under `deploy/.local/` (gitignored), builds the images with Docker Compose, starts PostgreSQL, Redis, NATS, the API, the gateway, and the console (`console/cmd/console`), creates a tenant named `local` on the first run, and prints a single-use enrolment token. `deploy/install-endpoint.sh` builds `endpoint-agent` and enrols it. `deploy/uninstall.sh` and `deploy/uninstall-endpoint.sh` remove the stack and the endpoint state.

The gateway generates an ECDSA P-256 CA on its volume (`ca.crt` mode 0644, `ca.key` mode 0600). `POST /v1/enrol` consumes `agtok_` plus 43 base64url characters. The database stores only the SHA-256 of that string. A security-definer function consumes the token, because the caller does not yet know the tenant and row level security would otherwise hide the row. The same transaction inserts the endpoint and the certificate serial. The private key is returned once and is not stored. After that, heartbeat and rotation require a client certificate whose URI SAN is `urn:agent-governance:tenant:<uuid>:endpoint:<uuid>`. Reuse is `409 token used`. An expired or unknown token is `401`. Revocation is `POST /v1/tenants/{id}/certificates/{serial}/revoke`. Rotation revokes the presented serial and issues a new one. A revoked certificate cannot rotate.

`deploy/helm/agent-governance` is the cluster shape of the same services. The API and the gateway share one pod and one CA volume. The chart refuses `api.replicas` or `gateway.replicas` above 1, because a second pod would mint a different CA. Passwords have no defaults. Policy and audit stay inside the API process. `workers.policy.enabled` and `workers.audit.enabled` schedule a health-only slot under that name for a later binary. Compose exposes the same slots behind the `split-workers` profile.

Images are built by the install and by the `install-e2e` CI job. They are not pushed from a pull request. `.github/workflows/release.yml` builds and pushes `api`, `gateway`, `console`, and `slot` to GHCR on pushes to `main` and on `v*.*.*` tags, tagged with the git SHA and `latest`. That workflow does not create version tags.

## Commands

Working directory: repository root. Toolchain: `go1.27.4 linux/amd64`, golangci-lint `v2.15.0`, Helm `v3.16.4`, Docker `29.1.3`, Compose `2.40.3`, PostgreSQL 16 for integration (the compose stack uses `postgres:16-alpine`).

```sh
make fmt-check
make lint
make test
GOVERNANCE_TEST_DATABASE_URL="$GOVERNANCE_TEST_DATABASE_URL" make integration
helm lint deploy/helm/agent-governance \
  --set postgres.password="$POSTGRES_PASSWORD" \
  --set postgres.appPassword="$GOVERNANCE_APP_PASSWORD" \
  --set redis.password="$REDIS_PASSWORD"
bash deploy/e2e/install_and_enrol.sh
```

## Test results

After merging `main` through `6869a1a` (spend tracking, the MCP allowlist, enforcement, the console, and the console copy in pull request #10), `make ci` passed: `make fmt-check`, `make lint` with 0 issues, and `make test` at 179 passed, 0 failed. `make integration` is 194 passed, 0 failed (those 179 unit tests plus 15 integration tests). Helm lint was already clean. The console image in this install is `console/cmd/console`, not the earlier status page. Detail is in `deploy/TEST-REPORT.md`.

## Evidence

- `docs/quick-start.md` is the admin path.
- `deploy/e2e/install_and_enrol.sh` prints `install_enrol_seconds=`.
- Earlier clocks, before the console image was `console/cmd/console`: clean runner on `da3789d` `install_enrol_seconds=116.990` ([run 47622321032](https://github.com/yansigit/agent-governance/actions/runs/47622321032)); docs commit `39c21f4` 122.259 seconds; enforcement merge `4a90b94` 131.219 seconds; local cold 67.380 seconds; local warm 15.961 seconds.
- Console-image install on `062b57f` ([run 47624075870](https://github.com/yansigit/agent-governance/actions/runs/47624075870)): `install_enrol_seconds=137.582`. The browser job failed because the seed wipe omitted the enrolment tables.
- Same install on `4fcf742` ([run 47624508009](https://github.com/yansigit/agent-governance/actions/runs/47624508009)), after that wipe fix, every job success: **`install_enrol_seconds=156.073`**.

## Honest negatives

- The Helm chart was rendered and linted. It was not installed into a cluster. The e2e path is Docker Compose, not kind.
- The console container is `console/cmd/console`. Sign-in is a local password. OIDC does not create a session.
- Policy evaluation and the audit log run in the API process. The `policy` and `audit` images are health slots. They are not the engine.
- Redis and NATS start and pass health checks. No code in this repository reads them yet.
- PostgreSQL and Redis on the compose network are not TLS. The gateway, which faces endpoints, is HTTPS, and traffic after enrolment is mTLS.
- If `server.crt` already exists, changing `GATEWAY_DNS_NAMES` does not mint a new server certificate. Delete the gateway volume.
- The release workflow's GHCR push has not run. It runs on `main`, which this branch does not update.
- `tag-bump` does not create or move a version tag. Image tags are the git SHA and `latest`.
- The chart has no NetworkPolicy. That is WP4.
- Terragrunt for an EKS account is not this package.
- `deploy/install-endpoint.sh` does not register `governance-hook`. That binary is `endpoint/agent/cmd/hook` and is part of the enforcement package on main.
- The first cold attempt on this VM failed before enrolment: leftover `iptables-legacy` had `FORWARD` policy `DROP`, so the API container timed out reaching PostgreSQL. Setting that policy to `ACCEPT` was a host fix, not a repository change. The 67.380 second run is after that fix. GitHub-hosted runners are a different Docker setup; the `install-e2e` job is the check that matters for CI.

## Out of scope

Enforcement, the kill switch, the MCP allowlist, and the console fleet UI are other wave-2 packages. This install names slots they can occupy. It does not implement them. Cilium and the Terragrunt customer install (WP1a) are later work.

## WP3 — OpenTelemetry stack

Date: 2026-12-07, on `wp3-otel`. Compose and the Helm chart now also start an OpenTelemetry Collector, Tempo, Prometheus, Loki, and Grafana. The API and the console export OTLP to the collector. Grafana signs in as `admin` with a password the operator supplies (anonymous Admin until 2027-01-01). The chart and the compose file hold no default for it. `otel.enabled` turns the chart resources off. Measurements, including collector 0.166.0 validate and a Tempo trace id, are in `observability/BUILD-REPORT.md`. This VM linted the chart (`1 chart(s) linted, 0 chart(s) failed`) and did not `docker compose up` the new services. The install-e2e job on the pull request is the compose check.
