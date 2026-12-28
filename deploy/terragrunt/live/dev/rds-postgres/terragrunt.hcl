include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../../modules/rds-postgres"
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
    postgres_security_group_id = "sg-mock-postgres"
  }
  mock_outputs_allowed_terraform_commands = ["validate", "plan"]
}

inputs = {
  subnet_ids            = dependency.network.outputs.private_subnet_ids
  kms_key_arn           = dependency.kms.outputs.key_arn
  security_group_id     = dependency.security_groups.outputs.postgres_security_group_id
  instance_class        = local.env.rds_instance_class
  multi_az              = local.env.rds_multi_az
  allocated_storage     = local.env.rds_allocated_storage
  backup_retention_days = local.env.backup_retention_days
  engine_version        = local.env.rds_engine_version
  ephemeral             = local.env.ephemeral
}
