include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../../modules/messaging"
}

dependency "kms" {
  config_path = "../kms"

  mock_outputs = {
    key_arn = "arn:aws:kms:us-east-1:aws:key/mock"
  }
  mock_outputs_allowed_terraform_commands = ["validate", "plan"]
}

inputs = {
  enabled     = false
  kms_key_arn = dependency.kms.outputs.key_arn
}
