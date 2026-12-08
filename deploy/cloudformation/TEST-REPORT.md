# TEST-REPORT — WP6 CloudFormation

## Local

| Check | Result |
| --- | --- |
| `bash deploy/cloudformation/validate.sh` | exit 0, cfn-lint 1.32.0 |
| `go test -count=1 ./testrig/ -run TestCloudFormationTemplate` | pass, 0.004s |
| `make fmt-check` | pass |
| `make test` | pass (testrig 4.197s) |
| `make lint` | pass, 0 issues, golangci-lint 2.15.0 |

## Not run

AWS API validation, stack operations, drift, rollback, and Trivy on this template. Reasons are in BUILD-REPORT.
