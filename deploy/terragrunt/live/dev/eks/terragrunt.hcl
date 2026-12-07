include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../../modules/eks"
}

locals {
  env = read_terragrunt_config(find_in_parent_folders("env.hcl")).locals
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
  cluster_name            = local.env.name_prefix
  kubernetes_version      = local.env.kubernetes_version
  vpc_id                  = dependency.network.outputs.vpc_id
  private_subnet_ids      = dependency.network.outputs.private_subnet_ids
  public_subnet_ids       = dependency.network.outputs.public_subnet_ids
  enabled                 = false
  endpoint_public_access  = false
  endpoint_private_access = true
}
