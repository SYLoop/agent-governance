# DORA metric definitions

The service in `ops/dora` computes four numbers from three streams.

## Deployment

A deployment is one release-ledger record: `version`, `from`, `to`, `recorded_at`, and `gates`. `recorded_at` is the production-ring time. For this repository that is the time the pull request merged to `main`.

A gate result of `failure` is recorded on the release. It is not, by itself, a change failure.

## Deployment frequency

Count of deployments whose `recorded_at` falls in the window, divided by the window length in days. The window is the earliest `recorded_at` through the latest. A zero-length window does not produce a per-day rate. The report also counts deployments per UTC day.

## Lead time for changes

For one deployment, lead time is `recorded_at` minus the earliest `committed_at` among that release's changes. The mean is the arithmetic mean of those durations. A release with no changes is left out of the mean. `committed_at` for the evidence file is the first commit's authored time on that pull request. `recorded_at` is `mergedAt`.

## Change failure rate

A failed release is a deployment that has at least one `rollback` or `kill` event naming its version. The rate is failed releases divided by deployments. Two events for the same release count once. A failed GitHub check run is not a change failure.

## MTTR

An incident has `opened_at` and, when the service is back, `restored_at`. MTTR is the mean of `restored_at - opened_at` over restored incidents. If none are restored, `mttr_computed` is false and `mttr_seconds` is not a measurement.

## What the evidence file is

`ops/dora/evidence/events.json` is merged pull requests 11 through 21, queried from GitHub on 2026-12-08. Pull requests 19, 20, and 21 were added after they merged. The failure and incident arrays are empty because this run had no rollback or kill-switch event stream to read. The report does not fill those with a guessed incident.
