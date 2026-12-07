# Quick start

This installs the Agent Governance control plane on a single machine and enrols one endpoint agent. The data stays on that machine.

You need:

- Docker with Compose v2
- Go 1.27, to build the endpoint agent from this checkout
- A shell, `curl`, and `python3`

The console URL is the product UI. Sign in with the email and password the install prints; the password is also `CONSOLE_BOOTSTRAP_PASSWORD` in `deploy/.local/compose.env`. Policy decisions and the audit log run inside the API process.

## Install the control plane

From the repository root:

```sh
./deploy/install.sh
```

The script builds container images, starts PostgreSQL, Redis, NATS, the API, the gateway, and the console, and prints a one-time enrolment token. The first run creates a tenant named `local`. A later run mints a new token for that same tenant.

It writes passwords, the CA certificate, and the token under `deploy/.local/`. That directory is not part of the git tree. Treat the token like a password: it enrols a machine into this control plane, and it works only once.

When the script finishes, these URLs are open on the machine:

| | |
|---|---|
| Console | http://127.0.0.1:8088 |
| API | http://127.0.0.1:8080 |
| Gateway | https://127.0.0.1:8443 |

Change the host ports by exporting `API_PORT`, `GATEWAY_PORT`, or `CONSOLE_PORT` before the first install.

## Enrol a machine

On the machine that should be governed, with the CA file and the token from the install output:

```sh
./deploy/install-endpoint.sh \
  --url https://127.0.0.1:8443 \
  --token agtok_... \
  --ca-file deploy/.local/ca.crt
```

For a different computer, copy `ca.crt` to that computer and use a gateway URL whose name is on the certificate. The certificate includes `localhost`, `gateway`, `127.0.0.1`, and `::1`. Set `GATEWAY_DNS_NAMES` (comma-separated) before the first install to add a DNS name, or `GATEWAY_IP_SANS` to add an IP.

The script builds `endpoint-agent`, exchanges the token for a client certificate, and checks that the gateway accepts that certificate. State is stored in `~/.agent-governance/` (`ca.crt`, `cert.pem`, `key.pem`, `endpoint.json`). The private key is mode 0600. The control plane does not keep a copy of the key.

Add `--run` to leave a heartbeat process in the background. Its pid is `~/.agent-governance/agent.pid`.

A second run with the same token fails. Mint another token with `./deploy/install.sh` (the stack is already up; the script prints a new token).

## Lost laptop

Revoke the certificate. The serial is in the endpoint's `endpoint.json`, and the tenant id was printed by the install.

```sh
curl -fsS -X POST \
  "http://127.0.0.1:8080/v1/tenants/${TENANT_ID}/certificates/${SERIAL}/revoke" \
  -H "X-Tenant-ID: ${TENANT_ID}" \
  -H "X-Actor: admin" \
  -H 'Content-Type: application/json' \
  -d '{}'
```

The next heartbeat with that certificate is rejected. Enrolment after that needs a new token. Rotating a certificate also revokes the one it replaces:

```sh
~/.agent-governance/bin/endpoint-agent rotate --state-dir ~/.agent-governance
```

Rotation only works while the current certificate is still valid. An expired or revoked certificate cannot rotate; enrol again with a new token.

## Uninstall

On the control-plane machine:

```sh
./deploy/uninstall.sh
```

This deletes the containers, the database volume, the CA, and `deploy/.local/`.

On an endpoint:

```sh
./deploy/uninstall-endpoint.sh
```

Add `--state-dir` if the agent was not installed in the home directory. `deploy/endpoint/endpoint-agent.service` is a sample systemd unit for an admin who copies the binary to `/usr/local/bin`. The install script does not register it.

## Cluster install

The Helm chart is `deploy/helm/agent-governance`. It needs three passwords and does not invent them. Read them from the environment or a secret store. Do not commit the values.

```sh
helm upgrade --install agent-governance deploy/helm/agent-governance \
  --set postgres.password="$POSTGRES_PASSWORD" \
  --set postgres.appPassword="$GOVERNANCE_APP_PASSWORD" \
  --set redis.password="$REDIS_PASSWORD"
```

Use a secret store you already run for those values. The chart's notes describe port-forward, a tenant, a token, and copying the CA out of the control-plane pod. The API and the gateway share that directory. Image names are `ghcr.io/yansigit/agent-governance/<api|gateway|console>:<git sha>`. Those images are published when `main` is updated, not from a pull request. Until then, load images you built yourself and set `image.tag`.

Compose and Helm also start an OpenTelemetry Collector, Tempo, Prometheus, Loki, and Grafana. Grafana listens on port 3000 and signs in anonymously as Admin. The dashboard is "Agent governance". Set `otel.enabled=false` on the chart to leave that stack out. No Grafana password is stored in the chart or the compose file.

## What this install does not do

- The console signs in with a local password. OIDC is advertised and does not create a session.
- Redis and NATS start so later services can use them. This package does not read either one.
- PostgreSQL on the compose network is not TLS. The gateway, which faces endpoints, is HTTPS, and enrolment after the token is mTLS.
- The AWS install is `deploy/terragrunt`. `bash deploy/terragrunt/scripts/install.sh` checks the modules offline and stops. Apply waits for an AWS login. The EKS unit is a stub and creates no cluster.
- Policy and audit are not separate containers. They run in the API, including the MCP allowlist and model decision routes. `docker compose --profile split-workers` starts health slots only, and those slots are not the policy engine.
- Spend tracking is a library (`services/spend`). The API process mounts its HTTP routes, including `PATCH /v1/budgets/{id}`, and leaves `GET /healthz` as the control-plane check. The ledger in this process is memory, so a restart clears it. `cmd/spend` can serve the same handler on its own port. Compose and Helm set `CONSOLE_SPEND_URL` to the API, so the console reads this ledger.
- `deploy/install-endpoint.sh` enrols the machine and can leave a heartbeat running. It does not install `governance-hook` into a harness. That hook is `endpoint/agent/cmd/hook`.
