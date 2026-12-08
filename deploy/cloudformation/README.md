# CloudFormation

`control-plane.yaml` is a second deployment path beside Terragrunt. It describes a VPC, an internal application load balancer, a Fargate service, PostgreSQL 16, Redis, IAM roles, and SSM parameters that hold secret ARNs. The listener is HTTPS on port 443. `CertificateArn` has no default.

RDS generates the master password. Redis AUTH is a Secrets Manager generated string. The template does not contain a password or an account id.

```sh
bash deploy/cloudformation/validate.sh
```

The script runs `cfn-lint` and does not call AWS. Stack create, update, drift detection, and rollback wait on an AWS login, the same gate as WP1b.
