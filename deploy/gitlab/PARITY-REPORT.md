# GitLab CI parity

Package: `.gitlab-ci.yml` and `deploy/gitlab`
Component: WP1d — GitLab CI mirror
Date: 2026-12-07
Base: `09802be51f8744f57de07ae3d82f834250e19c13` (`main`)

GitHub Actions is unchanged. `.gitlab-ci.yml` calls the same scripts and make targets. This file is the map. Command output from the offline checks is in `TEST-REPORT.md`.

## Jobs

| GitHub workflow | GitHub job | Command | GitLab job |
|---|---|---|---|
| `ci` | `format` | `make fmt-check` | `format` |
| `ci` | `lint` | `go mod download`, then `make lint`, after golangci-lint v2.15.0 | `lint` |
| `ci` | `unit-tests` | `make test` | `unit-tests` |
| `ci` | `integration-tests` | `make integration` | `integration-tests` |
| `ci` | `install-e2e` | `bash deploy/e2e/install_and_enrol.sh` | `install-e2e` |
| `ci` | `e2e` | `make e2e` | `e2e` |
| `ci` | `live-rig` | `make live-rig`, then `go run ./testrig/cmd/assert-skips --dir testrig/out` | `live-rig` |
| `ci` | `perf-smoke` | `bash acceptance/perf/smoke.sh` | `perf-smoke` |
| `ci` | `user-journeys` | `bash acceptance/journeys/operator.sh` with `PLAYWRIGHT_WITH_DEPS=1` | `user-journeys` |
| `ci` | `secret-scan` | `bash scripts/install-scanners.sh gitleaks`, then `bash scripts/secret-scan.sh` | `secret-scan` |
| `ci` | `supply-chain` | `bash scripts/install-scanners.sh syft grype`, then `bash scripts/supply-chain.sh` | `supply-chain` |
| `ci` | `gitguardian` | `bash scripts/require-gitguardian.sh` | `gitguardian` via `deploy/gitlab/gitguardian.sh` |
| `ci` | `iac` | `bash deploy/terragrunt/scripts/install-tools.sh`, then `bash deploy/terragrunt/scripts/install.sh`, then `bash deploy/cloudformation/trivy-config.sh` | `iac` |
| `ci` | `ci-gate` | exit non-zero unless every job above succeeded | `ci-gate` via `deploy/gitlab/ci-gate.sh` |
| `perf` | `perf` | `bash acceptance/perf/run.sh <mode>` | `perf` |
| `release` | `image-push` | `docker build` and `docker push` for api, gateway, console, and slot | `image-push` |
| `release` | `tag-bump` | prints that version tags are cut by a person | `tag-bump` |

`deploy/images/spend/Dockerfile` is not published by either pipeline.

## When they run

| Event | GitHub | GitLab |
|---|---|---|
| Pull request / merge request | `ci` jobs. No image publish | The same `ci` jobs. `image-push` and `tag-bump` are `when: never` |
| Push to `main` | `ci` jobs, plus `release` (`image-push` and `tag-bump`) | The same jobs. `image-push` uses `needs: []`, so it does not wait on `ci-gate`. The GitHub release workflow is separate and does not wait either |
| Tag `v*.*.*` | `release` `image-push` only. `ci.yml` does not run. `tag-bump` does not run | `image-push` only |
| Manual performance | `perf.yml` is `workflow_dispatch` only | `perf` is `when: manual` and `allow_failure: true`. It is not in `ci-gate`. Default mode is `full`. Set `PERF_MODE` to `smoke` to match the other input |
| Other branch, no merge request | `ci` does not run | `workflow:rules` does not create a pipeline |

`workflow:auto_cancel: on_new_commit: interruptible` plus `interruptible: true` is the cancel-in-progress behavior of the GitHub `ci` concurrency group. `image-push` and `tag-bump` are not interruptible. The GitHub `release` workflow has no cancel group, so a second push to `main` can also overlap a publish there.

## Services

| Image | Where GitHub starts it | Where GitLab starts it |
|---|---|---|
| `postgres:16` | `services:` on `integration-tests`, `e2e`, and `live-rig`. User `governance`, database `governance`, password `governance`. Health command `pg_isready -U governance -d governance` | The same service image, user, database, and password. `deploy/gitlab/prelude.sh postgres-loopback` runs `pg_isready` against the service alias, then forwards `localhost:5432` so the URL stays `postgres://governance:governance@localhost:5432/governance?sslmode=disable` |
| `postgres:16-alpine` | `deploy/compose.yaml`, started by `deploy/install.sh` inside `install-e2e` and `user-journeys` | The same Compose file and the same scripts |
| `redis:7-alpine` | Compose, same scripts. Not a GitHub Actions service container | Compose, same scripts. Not a GitLab service container |
| `nats:2.12.15-alpine` | Compose, same scripts. Not a GitHub Actions service container | Compose, same scripts. The pipeline does not retag it |

NATS stays on 2.12.15. `services/messaging` embeds `github.com/nats-io/nats-server/v2` v2.12.15. v2.11.10 was the release Grype reported nine high findings against. Those unit tests start an embedded server. They do not need a CI service.

`perf-smoke` and `perf` start their own `postgres:16` with `docker run` inside `acceptance/perf/run.sh`. Neither workflow adds a Postgres service for that job.

## Differences, and why

1. **Database hostname.** GitHub publishes service ports on the job's loopback. GitLab's service hostname is `postgres`. The prelude forwards `localhost:5432` to that hostname and rewrites the `localhost` hosts entry to `127.0.0.1`, so `make integration`, `make e2e`, and `make live-rig` keep the GitHub URL. GitLab CI has no `--health-cmd` field. The wait loop is `pg_isready`, which is the GitHub health command.

2. **Docker daemon.** GitHub-hosted runners are VMs. `docker run -p 127.0.0.1:` and the Compose bind mounts land on the job. GitLab.com shared runners execute the job in a container. `prelude.sh docker` starts `dockerd` in that container so the filesystem and `127.0.0.1` match. A shell executor, which is not a container, keeps the host daemon. `GITLAB_USE_HOST_DOCKER=1` is the override. This branch was not run here. Docker is not installed on the machine that wrote this file.

3. **Image registry.** `image-push` builds the same four Dockerfiles and tags the commit SHA and `latest`. GitHub pushes to `ghcr.io/<owner>/<name>`. GitLab pushes to `$CI_REGISTRY_IMAGE/<name>`. This pipeline has no GitHub token, so it cannot log in to GHCR. The password is passed on stdin (`--password-stdin`). The Helm value `image.registry` is still `ghcr.io/yansigit/agent-governance`. Neither pipeline rewrites it, and neither signs the images.

4. **GitGuardian.** The GitHub job always has `github.token`. GitLab has no such token. `deploy/gitlab/gitguardian.sh` exports `EVENT_NAME=pull_request` on `merge_request_event` and `EVENT_NAME=push` otherwise, sets `HEAD_SHA` and `MERGE_SHA` to `CI_COMMIT_SHA`, and runs `scripts/require-gitguardian.sh` when `GH_TOKEN` is set. With no token, a merge request fails with the missing-check message, and a branch push prints the same "secret-scan is the push gate" line the GitHub script prints when the app does not report. `gh` is installed only when the token is present.

5. **ci-gate status.** GitHub expands `needs.<job>.result` in the job script. GitLab does not. Each required job writes `$CI_JOB_STATUS` to `ci-status/<job>.txt` from `after_script`, with `artifacts: when: always`. `ci-gate` runs `when: always` and `deploy/gitlab/ci-gate.sh` accepts only `success`. `failed`, `canceled`, and a missing file fail the gate. The required names are the same thirteen jobs.

6. **Tool bootstrap.** The job image is `golang:1.27.4-bookworm` because `actions/setup-go` reads `go.work` (`go 1.27`) and the builds on this repo used 1.27.4. Node is v22.23.5, the current Node 22 when this file was written. `actions/setup-node` asks for major 22 and floats the patch. golangci-lint stays v2.15.0. `iac` installs `unzip` first because that image does not ship it and `ubuntu-latest` does. `ci-gate` and `tag-bump` use `bash:5.2` because they do not compile. A Go module cache under `.cache/` does not change the make targets.

7. **Timeouts.** `install-e2e`, `live-rig`, and `user-journeys` are 45 minutes. `perf-smoke` and `iac` are 20 minutes. `perf` is 30 minutes. Those match the GitHub `timeout-minutes`. `e2e` is 45 minutes here. GitHub does not set one, so the hosted default is 360 minutes. `image-push` is 60 minutes. GitHub does not set one. GitLab.com Free's project timeout defaults to 60 minutes, and a job cannot outlive it.

8. **secret-scan history.** `GIT_DEPTH: "0"` is GitHub's `fetch-depth: 0`.

9. **Permissions.** GitHub `ci` is `contents: read`. `image-push` adds `packages: write`. GitLab uses the predefined registry user and the job token. The pipeline does not push git and does not create tags.

## Gate

`ci-gate` requires `format`, `lint`, `unit-tests`, `integration-tests`, `install-e2e`, `e2e`, `live-rig`, `perf-smoke`, `user-journeys`, `secret-scan`, `supply-chain`, `gitguardian`, and `iac`. It does not require `perf`, `image-push`, or `tag-bump`. Supply-chain failure rules are unchanged: Grype `--fail-on high`, govulncheck on any reachable finding, `npm audit --audit-level=high`. The `iac` Trivy threshold stays `HIGH,CRITICAL`. `docs/release-gates.md` points here. The GitHub workflow remains the gate that runs on this repository.
