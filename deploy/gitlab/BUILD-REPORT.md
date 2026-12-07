# BUILD-REPORT

Package: `.gitlab-ci.yml` and `deploy/gitlab`
Component: WP1d — GitLab CI mirror
Date: 2026-12-07
Commit: based on `09802be51f8744f57de07ae3d82f834250e19c13`. The commit that adds this file is the pull request head. Putting that SHA in this line would change the commit, so the pull request records `git rev-parse HEAD` after the push.

## What was built

A GitLab CI pipeline that runs the product commands already used by GitHub Actions.

`.gitlab-ci.yml` has the fourteen `ci` jobs (`format`, `lint`, `unit-tests`, `integration-tests`, `install-e2e`, `e2e`, `live-rig`, `perf-smoke`, `user-journeys`, `secret-scan`, `supply-chain`, `gitguardian`, `iac`, `ci-gate`), the manual `perf` job, and the release jobs `image-push` and `tag-bump`. `deploy/gitlab/PARITY-REPORT.md` maps each GitHub Actions job to its GitLab job. `deploy/gitlab/MIRROR-RUNBOOK.md` is the push Derek runs after a GitLab.com project exists. `prelude.sh` installs Node 22, golangci-lint v2.15.0, `unzip`, `gh`, and an in-job Docker daemon, and it forwards `localhost:5432` to the Postgres service. `ci-gate.sh` fails unless the thirteen required status files say `success`. `gitguardian.sh` calls `scripts/require-gitguardian.sh` when `GH_TOKEN` is set.

The GitHub workflow files are not modified. NATS stays `nats:2.12.15-alpine` in Compose and in the Helm values, and `services/messaging` still requires `github.com/nats-io/nats-server/v2` v2.12.15. `testrig/gitlab_ci_test.go` locks the job list, the commands, the database URL, the empty `image-push` needs, and that pin.

## Commands

Working directory: `/agent/repos/agent-governance`. Go `go1.27.4 linux/amd64`. Python PyYAML 6.0.1. jsonschema 4.26.0. gitleaks 8.30.1. golangci-lint 2.15.0. gitlab-ci-local 4.76.1. Docker was not installed. shellcheck was not installed.

```sh
make fmt-check
cd testrig && go test -count=1 -timeout 180s .
GITLAB_CI_SCHEMA=/tmp/wp1d/ci.json bash deploy/gitlab/lint-ci.sh
bash deploy/gitlab/prelude.sh
CI_PIPELINE_SOURCE=merge_request_event CI_COMMIT_SHA=0123456789abcdef bash deploy/gitlab/gitguardian.sh
CI_PIPELINE_SOURCE=push CI_COMMIT_SHA=0123456789abcdef bash deploy/gitlab/gitguardian.sh
gitleaks detect --no-git --source . --redact --config .gitleaks.toml --exit-code 1 --no-banner
cd testrig && golangci-lint run --build-tags integration ./...
```

The GitLab CI schema file was downloaded to `/tmp/wp1d/ci.json` from `https://gitlab.com/gitlab-org/gitlab/-/raw/master/app/assets/javascripts/editor/schema/ci.json`. It is not committed. gitlab-ci-local was installed under `/tmp/wp1d/gcl` and invoked from that path. It is not on `PATH`, which is why `lint-ci.sh` reports it missing.

The Node v22.23.5 archive and the golangci-lint v2.15.0 archive were downloaded and checked with `sha256sum -c` against the sums pinned in `prelude.sh`. Both checks printed `OK`.

## Test results

`make fmt-check` exited 0. `go test` in `testrig` printed `ok` in 4.369s. `lint-ci.sh` printed `schema ok 0 errors` and the ci-gate success line, then exited non-zero on a fixture whose `lint` status was `failed` (the script's own check). `prelude.sh` with no arguments exited 2. The merge-request gitguardian path exited 1. The push path exited 0. gitleaks printed `no leaks found`. golangci-lint printed `0 issues.`

gitlab-ci-local validated the schema and the needs graph for a merge request, a push to `main`, and a tag `v1.2.3`. It did not run any job. Detail is in `TEST-REPORT.md`.

## Evidence

Command output quoted in `TEST-REPORT.md` is from this machine on 2026-12-07. The GitHub Actions run on the pull request is the execution of the existing workflow. It is not a GitLab pipeline.

## Honest negatives

No GitLab project was created. No token was created. Nothing was pushed to GitLab. No job in `.gitlab-ci.yml` was executed. `dockerd` was not started. Images were not built or pushed. `scripts/require-gitguardian.sh` was not executed, because the wrapper returns before that call when `GH_TOKEN` is unset. `make lint`, `make test` for the whole workspace, `make integration`, the e2e scripts, `install-e2e`, `live-rig`, `perf`, and `deploy/terragrunt/scripts/check.sh` were not run for this package. `scripts/supply-chain.sh` was not run. shellcheck was not installed, so it was not run. `bash -n` was.

A merge request pipeline is red on `gitguardian` and therefore on `ci-gate` until `GH_TOKEN` can see a successful GitGuardian Security Checks result for that SHA. A GitLab-only project, with no GitHub check for the commit, cannot go green on that job. That matches the GitHub pull-request rule, and it is a real limit of mirroring a GitHub App.

The Helm chart still names GHCR. GitLab image tags are not signed. GitHub image tags are not signed either.

`gitlab-ci-local --list` on this feature branch still printed the test jobs. `workflow:rules` would not create a pipeline for a branch push that is not `main` and not a merge request. The tool's `--list` did not show that suppression. The rules are the GitLab mechanism. They were schema-valid. They were not executed by GitLab.

## Out of scope

The mirror push (`MIRROR-RUNBOOK.md`). AWS apply. Changing the GitHub Actions behavior. Signing images. Retargeting the Helm registry. Floating the NATS tag.
