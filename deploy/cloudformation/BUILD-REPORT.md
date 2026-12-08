# BUILD-REPORT — WP6 CloudFormation

`bash deploy/cloudformation/validate.sh` and `bash deploy/cloudformation/trivy-config.sh` on 2026-12-08. Trivy is 0.77.0, installed by `deploy/terragrunt/scripts/install-tools.sh`. The checks bundle was downloaded to `/home/ubuntu/.cache/trivy/policy/content` (234.57 KiB).

| Check | Result |
| --- | --- |
| cfn-lint | 1.32.0, exit 0, no findings printed |
| Credential-shaped strings in the template | none found by the script |
| `trivy config --severity HIGH,CRITICAL --exit-code 1` | exit 0, 0 misconfigurations |

A scan of the template before the listener and scheme change reported 3 failures: AWS-0052 HIGH (invalid headers not dropped), AWS-0053 HIGH (internet-facing load balancer), AWS-0054 CRITICAL (HTTP listener). The template now drops invalid headers, uses an internal load balancer on the private subnets, and listens on HTTPS port 443. `CertificateArn` has no default. The numbers above are the scan after that change.

A separate `trivy config --severity LOW,MEDIUM --exit-code 0` reported 10 failures (LOW 7, MEDIUM 3) and exited 0. Those severities do not fail the job. IDs: AWS-0017, AWS-0034, AWS-0124 (four rules), AWS-0133, AWS-0176, AWS-0177, AWS-0178.

## Not run

- `aws cloudformation validate-template`. That call needs AWS.
- Stack create, rolling update, drift detection, and rollback. Same AWS login gate as WP1b. No timings and no drift report.
