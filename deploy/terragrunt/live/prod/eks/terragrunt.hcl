include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../../modules/eks"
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

dependency "network" {
  config_path = "../network"

  mock_outputs = {
    vpc_id             = "vpc-mock"
    private_subnet_ids = ["subnet-mock-a", "subnet-mock-b"]
    public_subnet_ids  = ["subnet-mock-c", "subnet-mock-d"]
  }
  mock_outputs_allowed_terraform_commands = ["validate", "plan"]
}

inputs = {
  cluster_name                 = local.env.name_prefix
  kubernetes_version           = local.env.kubernetes_version
  vpc_id                       = dependency.network.outputs.vpc_id
  private_subnet_ids           = dependency.network.outputs.private_subnet_ids
  public_subnet_ids            = dependency.network.outputs.public_subnet_ids
  enabled                      = local.env.eks_enabled
  endpoint_public_access       = length(local.env.eks_public_access_cidrs) > 0
  endpoint_public_access_cidrs = local.env.eks_public_access_cidrs
  endpoint_private_access      = true
  kms_key_arn                  = dependency.kms.outputs.key_arn
  log_retention_days           = local.env.log_retention_days
}
