# GitLab CI

`.gitlab-ci.yml` at the repository root is the GitLab CI pipeline. It runs the same commands as `.github/workflows/ci.yml`, `.github/workflows/perf.yml`, and `.github/workflows/release.yml`.

| File | What it is |
|---|---|
| `PARITY-REPORT.md` | Each GitHub Actions job, the GitLab job, and the differences |
| `MIRROR-RUNBOOK.md` | What to do after a GitLab.com project exists. The build stops before that push |
| `BUILD-REPORT.md` | What this package added |
| `TEST-REPORT.md` | What was executed locally, and what was not |
| `prelude.sh` | Installs the tools a GitHub-hosted runner already has |
| `ci-gate.sh` | Fails unless every required job status is `success` |
| `gitguardian.sh` | Calls `scripts/require-gitguardian.sh` when `GH_TOKEN` is set |
| `lint-ci.sh` | Offline YAML, shell, and gate checks |

GitHub Actions is the pipeline this repository runs. The GitLab file is not executed until the mirror runbook is followed.
