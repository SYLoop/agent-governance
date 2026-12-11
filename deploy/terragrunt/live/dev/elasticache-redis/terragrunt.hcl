include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../../modules/elasticache-redis"
}

locals {
  env = read_terragrunt_config(find_in_parent_folders("env.hcl")).locals
}

dependency "network" {
  config_path = "../network"

  mock_outputs = {
    private_subnet_ids = ["subnet-mock-a", "subnet-mock-b"]
  }
  mock_outputs_allowed_terraform_commands = ["validate", "plan"]
}

dependency "kms" {
  config_path = "../kms"

  mock_outputs = {
    key_arn = "arn:aws:kms:us-east-1:aws:key/mock"
  }
  mock_outputs_allowed_terraform_commands = ["validate", "plan"]
}

dependency "security_groups" {
  config_path = "../security-groups"

  mock_outputs = {
    redis_security_group_id = "sg-mock-redis"
  }
  mock_outputs_allowed_terraform_commands = ["validate", "plan"]
}

inputs = {
  subnet_ids              = dependency.network.outputs.private_subnet_ids
  azs                     = local.env.azs
  kms_key_arn             = dependency.kms.outputs.key_arn
  security_group_id       = dependency.security_groups.outputs.redis_security_group_id
  node_type               = local.env.redis_node_type
  node_count              = local.env.redis_node_count
  snapshot_retention_days = local.env.backup_retention_days
  engine_version          = local.env.redis_engine_version
  ephemeral               = local.env.ephemeral
}
