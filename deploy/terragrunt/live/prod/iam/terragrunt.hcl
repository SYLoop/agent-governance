include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../../modules/iam"
}

locals {
  env = read_terragrunt_config(find_in_parent_folders("env.hcl")).locals
}

dependency "kms" {
  config_path = "../kms"

  mock_outputs = {
    key_arn = "arn:aws:kms:us-east-1:aws:key/mock"
  }
  mock_outputs_allowed_terraform_commands = ["validate", "plan"]
}

dependency "rds" {
  config_path = "../rds-postgres"

  mock_outputs = {
    master_secret_arn = ""
    app_secret_arn    = "arn:aws:secretsmanager:us-east-1:aws:secret:app"
  }
  mock_outputs_allowed_terraform_commands = ["validate", "plan"]
}

dependency "redis" {
  config_path = "../elasticache-redis"

  mock_outputs = {
    secret_arn = "arn:aws:secretsmanager:us-east-1:aws:secret:redis"
  }
  mock_outputs_allowed_terraform_commands = ["validate", "plan"]
}

dependency "eks" {
  config_path = "../eks"

  mock_outputs = {
    oidc_provider_arn = ""
    oidc_provider_url = ""
    implemented       = false
  }
  mock_outputs_allowed_terraform_commands = ["validate", "plan"]
}

inputs = {
  # WP1b replaces these empty strings with the real provider. Roles stay
  # uncreated until then, including during a mocked plan.
  oidc_provider_arn = dependency.eks.outputs.oidc_provider_arn
  oidc_provider_url = dependency.eks.outputs.oidc_provider_url
  namespace         = local.env.namespace
  kms_key_arn       = dependency.kms.outputs.key_arn
  secret_arns = compact([
    dependency.rds.outputs.master_secret_arn,
    dependency.rds.outputs.app_secret_arn,
    dependency.redis.outputs.secret_arn,
  ])
}
