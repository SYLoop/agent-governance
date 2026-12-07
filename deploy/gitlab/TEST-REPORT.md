# TEST-REPORT

Package: `.gitlab-ci.yml` and `deploy/gitlab`
Component: WP1d — GitLab CI mirror
Date: 2026-12-07
Commit: based on `09802be51f8744f57de07ae3d82f834250e19c13`. The pull request head is the commit that adds this file.

## Scope

Offline checks of the GitLab CI file and the shell that implements the gate. This report does not cover a GitLab pipeline, a container build, or the product's integration and end-to-end suites. Those keep running on GitHub Actions. This package does not change their commands.

## Commands

Working directory `/agent/repos/agent-governance`. `go1.27.4 linux/amd64`. PyYAML 6.0.1. jsonschema 4.26.0. gitleaks 8.30.1. golangci-lint 2.15.0. gitlab-ci-local 4.76.1, invoked as `/tmp/wp1d/gcl/node_modules/.bin/gitlab-ci-local`. Docker was not installed (`docker: command not found`). shellcheck was not installed.

```sh
make fmt-check
cd testrig && go test -count=1 -timeout 180s .
GITLAB_CI_SCHEMA=/tmp/wp1d/ci.json bash deploy/gitlab/lint-ci.sh
bash deploy/gitlab/prelude.sh
CI_PIPELINE_SOURCE=merge_request_event CI_COMMIT_SHA=0123456789abcdef bash deploy/gitlab/gitguardian.sh
CI_PIPELINE_SOURCE=push CI_COMMIT_SHA=0123456789abcdef bash deploy/gitlab/gitguardian.sh
gitleaks detect --source . --redact --config .gitleaks.toml --exit-code 1 --no-banner
gitleaks detect --no-git --source . --redact --config .gitleaks.toml --exit-code 1 --no-banner
cd testrig && golangci-lint run --build-tags integration ./...
sha256sum -c   # node v22.23.5 archive and golangci-lint v2.15.0 archive
```

Schema file, not committed:

```sh
curl -fsSL -o /tmp/wp1d/ci.json https://gitlab.com/gitlab-org/gitlab/-/raw/master/app/assets/javascripts/editor/schema/ci.json
```

`/tmp/wp1d/ci.json` was 130341 bytes. `additionalProperties` points at the job definition. A copy of the pipeline with `format.timeout` set to the integer 45 produced one error: `45 is not of type 'string'`. The clean file producing zero errors is not a vacuous pass.

## Unit tests

`cd testrig && go test -count=1 -timeout 180s .` printed:

```text
ok  	github.com/yansigit/agent-governance/testrig	4.369s
```

That includes `TestGitLabCIJobsMatchGitHub`, `TestGitLabCICommands`, `TestGitLabCIScripts`, `TestGitLabCINoSecrets`, `TestNATSPinUnchanged`, and the existing workflow tests (`TestCIWorkflow`, `TestReleaseWorkflowIsMainOnly`, `TestPerfWorkflowIsManual`, `TestReleaseGatesDocument`). `TestGitLabCIScripts` runs `bash -n` on the three shell files and runs `ci-gate.sh` against a success directory, a directory where `lint` is `failed`, and an empty directory.

`golangci-lint run --build-tags integration ./...` in `testrig` printed `0 issues.`

`make fmt-check` exited 0.

## Integration tests

None. `make integration` was not run. It needs Postgres, and this package does not change the Go tests it executes. GitHub Actions `integration-tests` runs it on the pull request.

`lint-ci.sh` did run the gate script, which is the GitLab stand-in for reading `needs.*.result`:

```text
format=success lint=success unit-tests=success integration-tests=success install-e2e=success e2e=success live-rig=success perf-smoke=success user-journeys=success secret-scan=success supply-chain=success gitguardian=success iac=success
format=success lint=failed unit-tests=success integration-tests=success install-e2e=success e2e=success live-rig=success perf-smoke=success user-journeys=success secret-scan=success supply-chain=success gitguardian=success iac=success
ci-gate fixtures ok
schema ok 0 errors
```

The second line is the failing fixture. The script exited non-zero there, and `lint-ci.sh` treats that non-zero as the expected result.

`bash deploy/gitlab/prelude.sh` with no arguments exited 2 and printed:

```text
usage: prelude.sh postgres-loopback|node|golangci-lint|docker|gh|apt <packages>
```

The subcommands that install packages or start `dockerd` were not run.

## End-to-end tests

None. `make e2e`, `deploy/e2e/install_and_enrol.sh`, and `acceptance/journeys/operator.sh` were not run. They are the GitHub jobs `e2e`, `install-e2e`, and `user-journeys`, and the GitLab jobs call those same scripts. This machine has no Docker, so the install path could not start Compose.

## Live tests

No GitLab project, no GitLab API, and no registry.

`gitguardian.sh` was run with `GH_TOKEN` unset.

Merge request (`CI_PIPELINE_SOURCE=merge_request_event`), exit 1:

```text
GH_TOKEN is not set. GitLab CI cannot read GitHub check runs.
GitGuardian Security Checks did not succeed on 0123456789abcdef
```

Push, exit 0:

```text
GitGuardian did not report on push for 0123456789abcdef. secret-scan is the push gate.
```

`scripts/require-gitguardian.sh` was not reached. No `gh` API call was made. The SHA above is a fixture, not a commit that was queried.

gitleaks on git history (71 commits) printed `no leaks found`. `gitleaks detect --no-git` printed `no leaks found` after scanning about 1.77 MB. That second scan includes the uncommitted files.

## User-perspective tests

What Derek can do with this package before a GitLab project exists: read `.gitlab-ci.yml`, the parity report, and the runbook. He cannot press a GitLab pipeline button. The runbook's first git push is the gate, and it was not done.

gitlab-ci-local 4.76.1, without Docker, schema-validated the file (`json schema validated` in about 170 ms) and checked `needs`:

| Variables passed to `--list` | Jobs that were included |
|---|---|
| none (this branch) | the thirteen test jobs, `ci-gate` (`when: always`), `perf` (`manual`, `allow_failure` true). `image-push` and `tag-bump` were `when: never` and omitted |
| `CI_PIPELINE_SOURCE=merge_request_event` | the same list. No `image-push`, no `tag-bump` |
| `CI_COMMIT_BRANCH=main` and `CI_DEFAULT_BRANCH=main` | the test jobs, `ci-gate`, `image-push` (`needs` `[]`), `tag-bump` (`needs` `[]`), and manual `perf` |
| `CI_COMMIT_TAG=v1.2.3` | `image-push` only |

`--validate-dependency-chain` printed `All job dependencies are valid` for the merge request, the `main` push, and the tag. Exit code 0 in each case.

`--list` on this feature branch still printed the test jobs. A real GitLab pipeline would not be created: `workflow:rules` matches a merge request, the default branch, or a `v*.*.*` tag. The local tool did not apply that workflow suppression. No job script ran. The tool warned when predefined variables were overridden. That warning is from the tool, not a schema failure.

## Performance

No performance claim. `acceptance/perf/smoke.sh` and `acceptance/perf/run.sh` were not run. The archives checked with `sha256sum -c` both printed `OK`:

```text
golangci-lint-2.15.0-linux-amd64.tar.gz: OK
node-v22.23.5-linux-x64.tar.xz: OK
```

## Failures and negatives

- No GitLab runner executed `.gitlab-ci.yml`.
- `prelude.sh` `docker`, `node`, `golangci-lint`, `gh`, `postgres-loopback`, and `apt` were not executed. The checksums of the two archives were checked. The apt and dockerd paths were not.
- shellcheck was not installed and was not run. `bash -n` was run by `lint-ci.sh` and by `TestGitLabCIScripts`.
- `scripts/supply-chain.sh` was not run. The NATS pin was not changed. GitHub Actions `supply-chain` on the pull request is the run that matters for this head.
- `deploy/terragrunt/scripts/check.sh` was not run. The Terragrunt tree was not changed.
- `make test` outside `testrig` was not run.
- Image publish was not run. The registry login line was not run.
- A merge request with no `GH_TOKEN` fails `gitguardian`. That was executed locally and exited 1. It is the intended parity with a missing GitHub check, and it means the first GitLab merge request is red until the token is set and the check exists.
- gitlab-ci-local is not on `PATH`. `lint-ci.sh` prints `gitlab-ci-local: not on PATH`. The versioned binary under `/tmp` was what actually parsed the file.

## Evidence

The lines quoted above are the command output from this machine on 2026-12-07. `ci.json` and the gitlab-ci-local install were left in `/tmp` and are not part of the commit. After this file was written, `go test` in `testrig` and `gitleaks detect --no-git` were run again so the new report text is in the scan.
