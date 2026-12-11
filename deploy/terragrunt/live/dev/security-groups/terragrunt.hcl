include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../../modules/security-groups"
}

dependency "network" {
  config_path = "../network"

  mock_outputs = {
    vpc_id                     = "vpc-mock"
    vpc_cidr                   = "10.0.0.0/16"
    endpoint_security_group_id = "sg-mock-endpoints"
  }
  mock_outputs_allowed_terraform_commands = ["validate", "plan"]
}

dependency "eks" {
  config_path = "../eks"

  mock_outputs = {
    node_security_group_id = ""
  }
  mock_outputs_allowed_terraform_commands = ["validate", "plan"]
}

inputs = {
  vpc_id                     = dependency.network.outputs.vpc_id
  vpc_cidr                   = dependency.network.outputs.vpc_cidr
  endpoint_security_group_id = dependency.network.outputs.endpoint_security_group_id
  alb_ingress_cidrs          = []
  # Pods use the EKS node security group; empty until the cluster exists.
  data_client_security_group_ids = compact([dependency.eks.outputs.node_security_group_id])
}
