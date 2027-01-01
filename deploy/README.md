# Deploy

Self-host install for the control plane.

| Path | What it is |
|---|---|
| `install.sh` | One command: build images, start the stack, mint a one-time enrolment token |
| `uninstall.sh` | Remove containers, volumes, and `deploy/.local` |
| `install-endpoint.sh` | Build the endpoint agent, enrol it with a token, and report whether a policy block and the kill poller work on the machine |
| `uninstall-endpoint.sh` | Delete an endpoint's certificate state |
| `compose.yaml` | API, gateway, console, PostgreSQL, Redis, NATS, and the OpenTelemetry stack (collector, Tempo, Prometheus, Loki, Grafana). Policy and audit containers are behind the `split-workers` profile |
| `helm/agent-governance` | The same shape for a cluster |
| `terragrunt/` | OpenTofu modules and Terragrunt live units for the AWS control-plane dependencies. The offline check is `scripts/install.sh`. Apply waits for an AWS login |
| `e2e/install_and_enrol.sh` | Clean install, enrolment, reuse, rotation, and revocation |
| `gitlab/` | GitLab CI parity with the GitHub Actions workflows. The pipeline file is `.gitlab-ci.yml`. The mirror steps are `gitlab/MIRROR-RUNBOOK.md` |

Images are built by the install and by CI. They are pushed to GHCR only from the `release` workflow (a `main` commit that passed `ci`; a version tag only names those images), not from pull requests. The GitLab `image-push` job builds those same four images and pushes the commit SHA and `latest` to the GitLab Container Registry on pushes to the default branch and on version tags. It does not run until the mirror runbook is followed.

`deploy/.local/` holds generated passwords, the CA, and enrolment tokens. It is gitignored. Do not commit it.

The `api` container is `services/api/cmd/controlplane`. Kill-switch, redacted-event, and spend routes are part of that process. Startup migration creates `kill_switches`, `kill_deliveries`, `harness_sessions`, `session_events`, and the spend ledger tables. The spend ledger mounted in this process persists in PostgreSQL. There is no separate kill-switch container. A spend process can serve the same handler; this compose file does not start one. `install-endpoint.sh` builds `endpoint/agent/cmd/endpoint-agent`, which enrols and heartbeats. It does not start `endpoint/agent/cmd/agent`, the process that long-polls the kill API; its closing `endpoint-agent check` warns when that process or a registered `governance-hook` is missing. That poller authenticates with `X-Tenant-ID` on the API, not with the enrolment client certificate.

Quick-start: [`docs/quick-start.md`](../docs/quick-start.md).
