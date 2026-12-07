# TEST-REPORT

Package: deploy, plus enrolment in services/gateway, services/api, services/store, contracts/enrolment, and endpoint/agent
Component: WP0.5 component 9 — one-command self-host install and endpoint enrolment
Date: 2026-12-06
This branch sits on `main` at `6869a1a` (through the console, plus the console copy in pull request #10). Passwords for Helm and Compose in the install e2e are generated with `openssl rand` when the script runs. Test counts below are from the tree after that console merge. The install clock measured on the earlier head `4fcf742` is `install_enrol_seconds=156.073`.

## Scope

Enrolment (token, certificate, mTLS, revoke, rotate) and the self-host install that a first-time admin runs. This report does not cover policy evaluation, the audit chain, or inventory discovery except where those packages' existing tests ran in the same `make` commands.

## Commands

Working directory: `/agent/repos/agent-governance`. Toolchain: `go1.27.4 linux/amd64`, golangci-lint `v2.15.0`, Helm `v3.16.4`, Docker `29.1.3`, Compose `2.40.3`.

Integration used PostgreSQL 16:

The integration database was a local PostgreSQL 16 container. Its superuser password was supplied in the environment for that container and is not written here. `make integration` reads `GOVERNANCE_TEST_DATABASE_URL`. The store tests create the `governance_app` role in that database. Nothing under `deploy/.local/` is committed.

```sh
make fmt-check
make lint
make test
GOVERNANCE_TEST_DATABASE_URL="$GOVERNANCE_TEST_DATABASE_URL" make integration
```

Pass/fail counts below are from `go test -count=1 -v` per module, counting `--- PASS:` and `--- FAIL:` lines. `make test` does not pass `-tags integration`. `make integration` does, and it also runs the unit tests.

```sh
bash deploy/e2e/install_and_enrol.sh
```

That script generates the Helm and Compose passwords with `openssl rand` when it runs. The values are not in the repository.

## Unit tests

Command: `make test`, which is `go test ./...` in each module. Counted with `go test -count=1 -v` after merging `main` through `6869a1a`: **179 passed, 0 failed**. `make ci` (fmt-check, lint, test) passed on that tree. Lint reported 0 issues, including `services/spend`, `services/policy`, `endpoint/agent/enforce`, and `console`.

Enrolment cases in that set:

- `TestEnrolJSONFields` — the JSON field names the agent and the API share.
- `TestIssueClientCertIsSignedByCA` — the CA signs a client certificate, the URI SAN parses, and a foreign CA does not verify it.
- `TestAuthorityPersists` — a second load of the same directory keeps the CA fingerprint.
- `TestEnrolmentRequiresMTLSAfterToken` — in-memory directory and a real TLS listener: a valid token returns a certificate, reuse is 409, an expired token is 401, heartbeat without a certificate is `mtls required`, heartbeat with the certificate is 200, the revoked certificate is `cert revoked`, and rotation rejects the old certificate.
- `TestHealthAndCADoNotNeedATenant` — `GET /healthz` and `GET /v1/ca`.
- `TestEnrolRejectsMismatchedCA` — the agent refuses a gateway whose CA fingerprint is not the file it was given.
- `TestWriteStateKeepsKeyPrivate` — `key.pem` is mode 0600.

`make fmt-check` passed. `make lint` (golangci-lint v2.15.0, `--build-tags integration`) reported 0 issues in every module.

## Integration tests

Command: `make integration` with `GOVERNANCE_TEST_DATABASE_URL` set as above, after merging `main` through `6869a1a`. Counted with `go test -tags integration -count=1 -v`: **194 passed, 0 failed**. That includes the 179 unit tests. The 15 integration tests, all passed:

- `TestEnrolmentTokenSingleUseAndCertRevocation` — a valid token enrols once, a second tenant sees no token rows, reuse returns `token used`, an already-expired token is rejected and not marked used, revoke is idempotent, and rotate rejects the old serial.
- `TestEnrolmentTokenConsumeIsSingleWinner` — two concurrent consumes of one token: one succeeds, the other gets `token used`.
- `TestEnrolmentHTTPIssuesCertAndRequiresMTLS` — HTTP against the API and a TLS gateway on the same database: mint, reject a 10-second TTL (the minimum is 60), enrol, reject reuse, reject an expired token, require mTLS, accept the client certificate, revoke it, enrol again, rotate, reject the old certificate, accept the new one.
- `TestMigrateRejectsSuperuserRole`, `TestCrossTenantReadsDenied`, `TestHarnessAliasEvaluationAndEffectivePolicy`, `TestTamperFailsVerificationAndExportStaysInsideTenant`, `TestHTTPCrossTenantDenied`, `TestHTTPEvaluateExportAndPropagation` — existing control-plane tests, still passing.
- `TestDecisionsAreVersionedAuditedAndIsolated`, `TestHTTPDecisionsAllowDenyDriftAndIsolation` — MCP allowlist and model decisions from `main`, still passing.
- `TestRecordAppendsHashChainedAudit` — spend tracking appends to the audit chain, still passing.
- `TestIntegrationRoleMatrix`, `TestIntegrationCrossTenantTamperAndExport`, `TestIntegrationHTMLShowsTamper` — console role checks against PostgreSQL, still passing.

The first run of `TestEnrolmentHTTPIssuesCertAndRequiresMTLS` failed: the test clock was 09:00 UTC and the wall clock was 07:06 UTC, so the TLS client rejected the server certificate as not yet valid. The test now freezes the API and the gateway to `time.Now()` so the certificate and the TLS stack share one clock. The rerun passed. That failure is not still open.

## End-to-end tests

Command: `bash deploy/e2e/install_and_enrol.sh`.

The script renders and lints the Helm chart, uninstalls any previous stack, times `deploy/install.sh` plus `deploy/install-endpoint.sh`, builds the `split-workers` slot images, checks that the same token is rejected, that the pre-rotation certificate is rejected, and that an API revoke makes the next heartbeat fail, then uninstalls the control plane and the endpoint state.

Result: **passed**. The script printed `enrolment checks passed` and exited 0.

One cold attempt before that exited 1. `deploy/install.sh` built the images, PostgreSQL became healthy, and the API container logged `dial tcp 172.18.0.2:5432: connect: connection timed out`. On this VM, `iptables-legacy` still had `FORWARD` policy `DROP` and rules only for `docker0`, so packets on the compose bridge were dropped. `sudo iptables-legacy -P FORWARD ACCEPT` cleared it. That is not a change in this repository. The successful run is the one after that host fix.

## Live tests

None. No cloud account, no hosted control plane, and no Kubernetes cluster. Helm was `helm template` and `helm lint` only. GHCR was not pushed to.

## User-perspective tests

The e2e script is the admin path in `docs/quick-start.md`: `deploy/install.sh`, then `deploy/install-endpoint.sh` with the printed token and `deploy/.local/ca.crt`. The agent printed `enrolled endpoint ed748007-2a69-4c32-a913-0b0587954ef1 tenant f59336d0-16cc-471d-9e39-306621e62ead`. That run's console container was the status page (`GET /healthz`). This merge builds `console/cmd/console` instead, and the compose health check is `GET /login`. That binary has not been walked in a browser as part of this install report. Uninstall removed the containers, the volumes, and `deploy/.local`.

## Performance

No throughput or fleet-scale claim.

Wall clock of `deploy/install.sh` plus `deploy/install-endpoint.sh`, measured inside `deploy/e2e/install_and_enrol.sh` with `date +%s.%N`. The clock includes image build and the first enrolment. It does not include Helm render, the slot-image build, the later revoke checks, or uninstall.

- GitHub-hosted `ubuntu-latest`, job `install-e2e` on `4fcf742` in run [47624508009](https://github.com/yansigit/agent-governance/actions/runs/47624508009): **156.073 seconds**. Log line: `install_enrol_seconds=156.073`. That run builds `console/cmd/console`, and every job including `e2e` and `ci-gate` succeeded.
- The same image on `062b57f` in run [47624075870](https://github.com/yansigit/agent-governance/actions/runs/47624075870): **137.582 seconds**. The install job passed. The browser job failed before the wipe fix.
- Earlier clocks, before that console image: [47622321032](https://github.com/yansigit/agent-governance/actions/runs/47622321032) **116.990 seconds** (`da3789d`); docs commit `39c21f4` **122.259 seconds**; enforcement merge `4a90b94` **131.219 seconds**.
- This cloud agent VM, after `docker image rm` of the app images and of `golang:1.27-bookworm`, `debian:bookworm-slim`, `nginx:1.27-alpine`, `postgres:16-alpine`, `redis:7-alpine`, `nats:2.11-alpine`, and `docker builder prune -af`: **67.380 seconds**. That local cold run was the status-page console image.
- Same script on that VM when those images were already present: **15.961 seconds**.

156.073 seconds is the install measured on `4fcf742`, the commit whose CI first went fully green with the console image and the wipe fix. 137.582 seconds is the same scripts on the previous commit. The gap is runner time. None of these is a laptop budget.

## Failures and negatives

- The TLS clock failure and the iptables-legacy failure are described above. Both were fixed before the numbers in this report. The iptables fix is host-only.
- Run [47624075870](https://github.com/yansigit/agent-governance/actions/runs/47624075870) job `e2e` failed: `CONSOLE_E2E_SEED` truncated `tenants` while `enrolment_tokens` and `endpoint_certs` still referenced them (`SQLSTATE 0A000`). The wipe now includes those two tables. Run [47624508009](https://github.com/yansigit/agent-governance/actions/runs/47624508009) on that fix passed, including `e2e` and `ci-gate`.
- `go test` was not run with `-race`.
- The Helm chart was not applied to a cluster. A bad manifest that lint accepts would not have been caught.
- Compose Postgres and Redis are not TLS. That was not tested as a negative probe; it is how the stack is written.
- The release workflow was not executed. Pull-request CI does not push images.
- A 10-second token TTL is rejected as invalid rather than stored and expired. Expiry is tested by inserting a token whose `expires_at` is already past, and by the rule that `expires_at <= now` does not mark the token used.
- Server-certificate regeneration when DNS names change was not exercised.

## Evidence

Local commands and the lines they produced:

```text
make fmt-check          # exit 0
make lint               # 0 issues in each module
unit                    # 179 passed, 0 failed (after merging main through 6869a1a)
integration             # 194 passed, 0 failed (after merging main through 6869a1a)
helm lint               # 1 chart(s) linted, 0 chart(s) failed
install_enrol_seconds=67.380
enrolled endpoint ed748007-2a69-4c32-a913-0b0587954ef1 tenant f59336d0-16cc-471d-9e39-306621e62ead
enrolment checks passed
```

The 15.961 second rerun is the same script with images already built.

## WP3 — OpenTelemetry stack

Date: 2026-12-07. `helm lint deploy/helm/agent-governance` with generated passwords exited 0: `1 chart(s) linted, 0 chart(s) failed`. `helm template` with `otel.enabled=false` contained no `OTEL_` settings. Collector `validate`, Loki `-verify-config`, and Tempo `-config.verify=true` exited 0 on the committed files. Those commands and the exported series are in `observability/TEST-REPORT.md`. `deploy/e2e/install_and_enrol.sh` was not re-run here after the new services were added. `testrig/install_test.go` now expects the collector, Tempo, Prometheus, Loki, and Grafana service names, and `go test` in `testrig` passed.

CI run of `4fcf742`, all success: https://github.com/yansigit/agent-governance/actions/runs/47624508009

| Job | Result | Link |
|---|---|---|
| format | success | https://github.com/yansigit/agent-governance/actions/runs/47624508009/job/146002810458 |
| lint | success | https://github.com/yansigit/agent-governance/actions/runs/47624508009/job/146002810526 |
| unit-tests | success | https://github.com/yansigit/agent-governance/actions/runs/47624508009/job/146002810467 |
| integration-tests | success | https://github.com/yansigit/agent-governance/actions/runs/47624508009/job/146002810478 |
| install-e2e | success | https://github.com/yansigit/agent-governance/actions/runs/47624508009/job/146002810208 |
| e2e | success | https://github.com/yansigit/agent-governance/actions/runs/47624508009/job/146002810449 |
| ci-gate | success | https://github.com/yansigit/agent-governance/actions/runs/47624508009/job/146003604849 |

CI run of `da3789d`, all success: https://github.com/yansigit/agent-governance/actions/runs/47622321032

| Job | Result | Link |
|---|---|---|
| format | success | https://github.com/yansigit/agent-governance/actions/runs/47622321032/job/145995955384 |
| lint | success | https://github.com/yansigit/agent-governance/actions/runs/47622321032/job/145995955147 |
| unit-tests | success | https://github.com/yansigit/agent-governance/actions/runs/47622321032/job/145995955155 |
| integration-tests | success | https://github.com/yansigit/agent-governance/actions/runs/47622321032/job/145995955161 |
| install-e2e | success | https://github.com/yansigit/agent-governance/actions/runs/47622321032/job/145995955074 |
| ci-gate | success | https://github.com/yansigit/agent-governance/actions/runs/47622321032/job/145996658164 |
