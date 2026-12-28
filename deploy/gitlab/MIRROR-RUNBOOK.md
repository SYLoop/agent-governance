# Mirror runbook

WP1d stops here. This build did not create a GitLab project, did not create a token, and did not push anywhere except the `wp1d-gitlab-ci` branch on GitHub.

Pull mirroring and push mirroring are not part of GitLab.com Free. Do not put a token in a git remote URL or in a command argument. Use SSH, or an HTTPS credential helper that reads the secret from storage.

## After a GitLab.com project exists

1. Create an empty project on the Free tier. Do not let GitLab add a README commit. Name the default branch `main`. Match the GitHub repository's visibility.

2. Add the project as a second remote and push this branch. Replace the path with the project you created:

```sh
git remote add gitlab git@gitlab.com:<namespace>/<project>.git
git push gitlab wp1d-gitlab-ci
```

3. Open a merge request from `wp1d-gitlab-ci` into `main`. The pipeline source has to be `merge_request_event`. A branch push with no merge request does not start a pipeline. That matches GitHub Actions, which does not run `ci` on a non-main branch unless it is a pull request.

4. Enable shared runners under Settings → CI/CD → Runners. Enable the container registry before any push of `main` or a `v*.*.*` tag. If the registry variables are empty, `image-push` exits before it builds.

5. Add a CI/CD variable named `GH_TOKEN`. Mask it. Do not protect it if merge request pipelines run on unprotected branches: protected variables are hidden there, and `gitguardian` then fails closed. The value is a GitHub personal access token that can read check runs on `yansigit/agent-governance`. Do not commit it, and do not pass it as an argument. `GITHUB_REPOSITORY` is already `yansigit/agent-governance` in `.gitlab-ci.yml`. Override that variable only if the checks live on a different repository.

6. The merge request pipeline runs the `ci` jobs and not `image-push` or `tag-bump`. `perf` is a manual job and is not part of `ci-gate`. `gitguardian` stays red until `GH_TOKEN` can see a successful GitGuardian Security Checks result for that commit. That is the same pull-request rule as `.github/workflows/ci.yml`. `secret-scan` still runs.

7. Merging to `main` runs the `ci` jobs again, plus `image-push` and `tag-bump`. `image-push` logs in to the GitLab registry with the job token on stdin and pushes `api`, `gateway`, `console`, and `slot`, tagged with the commit SHA and `latest`. It does not sign them. The Helm chart still names GHCR.

8. A version tag matching `v*.*.*` runs `image-push` only. Cut the tag by hand. `tag-bump` does not create one.

9. Settings → Merge requests → "Pipelines must succeed" is the Free-tier switch that blocks a merge on a red pipeline. This build did not change that setting.

10. Check the project's CI/CD minute quota before repeating the pipeline. `install-e2e`, `e2e`, `live-rig`, and `user-journeys` each have a 45 minute ceiling.

Do not add AWS credentials for this pipeline. `iac` does not apply and does not plan against AWS.

## Self-hosted Docker runner (measured 2026-12-11)

A self-hosted runner with the Docker executor needs two settings for the jobs
that start their own dockerd (install-e2e, perf-smoke, user-journeys,
image-push):

- `privileged = true`, as on GitLab.com shared runners.
- `volumes = ["/cache", "/var/lib/docker"]`. Without a volume there, the
  in-job dockerd puts overlayfs on top of the job container's own overlayfs,
  and image builds fail with `failed to mount ... fstype: overlay`.

A privileged job has root on the runner host. Run it only for a private,
locked project, and remove the runner when the run is done.
