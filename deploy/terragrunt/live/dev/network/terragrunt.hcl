include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../../modules/network"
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

inputs = {
  region             = local.env.region
  cidr_block         = local.env.vpc_cidr
  azs                = local.env.azs
  enable_nat_gateway = local.env.enable_nat_gateway
  single_nat_gateway = local.env.single_nat_gateway
  log_retention_days = local.env.log_retention_days
  kms_key_arn        = dependency.kms.outputs.key_arn
}
