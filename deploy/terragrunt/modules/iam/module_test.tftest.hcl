mock_provider "aws" {}

run "no_roles_without_oidc" {
  command = plan

  variables {
    name_prefix = "ag-test"
  }

  assert {
    condition     = length(aws_iam_role.service) == 0 && output.implemented == false
    error_message = "WP1a must not create IRSA roles before the EKS OIDC provider exists."
  }
}

run "roles_are_scoped" {
  command = plan

  variables {
    name_prefix       = "ag-test"
    oidc_provider_arn = "arn:aws:iam::aws:oidc-provider/oidc.eks.us-east-1.amazonaws.com/id/mock"
    oidc_provider_url = "oidc.eks.us-east-1.amazonaws.com/id/mock"
    secret_arns       = ["arn:aws:secretsmanager:us-east-1:aws:secret:ag-test/postgres-app"]
    kms_key_arn       = "arn:aws:kms:us-east-1:aws:key/mock"
  }

  assert {
    condition     = length(aws_iam_role.service) == 3 && output.implemented == true
    error_message = "api, gateway, and console each need a role once OIDC exists."
  }

  assert {
    condition     = !strcontains(aws_iam_role_policy.service["api"].policy, "\"*\"") && strcontains(aws_iam_role_policy.service["api"].policy, "arn:aws:secretsmanager:us-east-1:aws:secret:ag-test/postgres-app")
    error_message = "The API policy must name the secret ARN and must not use a wildcard resource."
  }
}
