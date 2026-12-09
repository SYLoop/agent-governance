# BUILD-REPORT

Package: `.github/workflows` and every Go module (repository-wide migration)
Change: PR [#27](https://github.com/SYProds/agent-governance/pull/27), module path and registry moved to `SYProds`, CI jobs without Docker routed to the `syprods-local` self-hosted runner group.
Date: 2026-12-09

## What changed

- Go module path `github.com/yansigit/agent-governance` -> `github.com/SYProds/agent-governance` in every `go.mod` and import.
- Images: `ghcr.io/syprods/agent-governance/{api,gateway,console,slot}`.
- `runs-on` for `format`, `lint`, `unit-tests`, `gitguardian`, `ci-gate`, `release-ledger`, `tag-bump` is `syprods-local` unless `vars.SYPRODS_CI == 'hosted'` or the PR is from a fork. Jobs that use `services:`, Docker, apt, or install to `/usr/local/bin` stay on `ubuntu-latest` (the runner has no root).

## Why ci-gate and gitguardian failed

Run [48199280529](https://github.com/SYProds/agent-governance/actions/runs/48199280529) on `0af72c9`:

- `ci-gate` failed because `lint=cancelled gitguardian=cancelled`. Both were cancelled by `concurrency: cancel-in-progress` when run [48200524591](https://github.com/SYProds/agent-governance/actions/runs/48200524591) started on the same ref at 00:56:45Z. Neither job had failed on its own merits.
- `gitguardian` (`scripts/require-gitguardian.sh`) waits up to 240 s for a `GitGuardian Security Checks` check run on the head or merge SHA. The GitGuardian app had posted that check on earlier PRs (#24, #25, #26) but never on `0af72c9`: the app was linked to the `SYProds` org after this commit was pushed, and it scans on push/PR events only. On run 48200524591 `lint` passed on `syprods-local` and `gitguardian` failed with "did not succeed".

Fix: push a new commit to the PR branch (this report) so the GitGuardian app receives a `pull_request` event and scans the head. No workflow change was needed; the gate script is correct.

## Verification

Local, Go 1.27.0, on the PR branch:

- `make fmt-check`: clean.
- `go vet ./...` in every workspace module: clean.
- `make test` (every module in `go.work`): exit 0, no failures.
- `grep -rn yansigit` over `*.go`, `go.mod`, `*.yml`, `*.yaml`: no matches.

CI: see the PR checks on the commit that adds this file. The merge is gated on `ci-gate` success, which requires all 13 jobs including `gitguardian`.

## Known gaps

- `secret-scan`, `supply-chain`, `iac` stay on hosted runners because their install scripts write to `/usr/local/bin`. Moving them needs a user-writable `SCANNER_BIN` on `syprods-local`.
- Historical reports still link `yansigit/...` URLs; GitHub redirects them.
