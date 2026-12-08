# BUILD-REPORT — WP6 CloudFormation

`bash deploy/cloudformation/validate.sh` on 2026-12-08.

| Check | Result |
| --- | --- |
| cfn-lint | 1.32.0, exit 0, no findings printed |
| Credential-shaped strings in the template | none found by the script |

## Not run

- `aws cloudformation validate-template`. That call needs AWS.
- Stack create, rolling update, drift detection, and rollback. Same AWS login gate as WP1b. No timings and no drift report.
- Trivy on this template. `trivy` is not installed on this machine. The existing iac job scans `deploy/terragrunt`, not this directory.
- An HTTPS listener. The template listens on port 80. There is no ACM certificate to attach.
