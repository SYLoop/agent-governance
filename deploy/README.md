# Deploy

Self-host install for the control plane.

| Path | What it is |
|---|---|
| `install.sh` | One command: build images, start the stack, mint a one-time enrolment token |
| `uninstall.sh` | Remove containers, volumes, and `deploy/.local` |
| `install-endpoint.sh` | Build the endpoint agent and enrol it with a token |
| `uninstall-endpoint.sh` | Delete an endpoint's certificate state |
| `compose.yaml` | API, gateway, console, PostgreSQL, Redis, and NATS. Policy and audit containers are behind the `split-workers` profile |
| `helm/agent-governance` | The same shape for a cluster |
| `e2e/install_and_enrol.sh` | Clean install, enrolment, reuse, rotation, and revocation |

Images are built by the install and by CI. They are pushed to GHCR only from the `release` workflow (pushes to `main` and version tags), not from pull requests.

`deploy/.local/` holds generated passwords, the CA, and enrolment tokens. It is gitignored. Do not commit it.

Quick-start: [`docs/quick-start.md`](../docs/quick-start.md).
