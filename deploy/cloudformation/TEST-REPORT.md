# TEST-REPORT — WP6 CloudFormation

## Local

| Check | Result |
| --- | --- |
| `bash deploy/cloudformation/validate.sh` | exit 0, cfn-lint 1.32.0 |
| `bash deploy/cloudformation/trivy-config.sh` | exit 0, Trivy 0.77.0, 0 HIGH/CRITICAL misconfigurations |
| `go test -count=1 ./testrig/ -run TestCloudFormationTemplate` | pass, 0.004s |
| `make fmt-check` | pass |
| `make test` | pass (testrig 4.248s) |
| `make lint` | pass, 0 issues, golangci-lint 2.15.0 |

## Not run

AWS API validation, stack operations, drift, and rollback. Reasons are in BUILD-REPORT. LOW and MEDIUM Trivy findings were printed and do not fail the job.
