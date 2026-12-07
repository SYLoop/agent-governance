include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../../modules/messaging"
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
  kms_key_arn                   = dependency.kms.outputs.key_arn
  max_receive_count             = local.env.messaging_max_receive_count
  visibility_timeout_seconds    = local.env.messaging_visibility_timeout_seconds
  message_retention_seconds     = local.env.messaging_retention_seconds
  dlq_message_retention_seconds = local.env.messaging_dlq_retention_seconds
}
