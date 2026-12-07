# Shared remote state and provider for every live unit.
# The bucket and lock table are created by modules/state-backend.
# Do not pass --backend-bootstrap. That path would create a second bucket
# and it needs AWS credentials this tree does not have.
locals {
  env = read_terragrunt_config(find_in_parent_folders("env.hcl")).locals
}

remote_state {
  backend = "s3"
  generate = {
    path      = "backend.tf"
    if_exists = "overwrite_terragrunt"
  }
  config = {
    bucket         = get_env("TG_STATE_BUCKET", "agent-governance-tfstate-placeholder")
    key            = "${path_relative_to_include()}/tofu.tfstate"
    region         = local.env.region
    encrypt        = true
    dynamodb_table = get_env("TG_STATE_LOCK_TABLE", "agent-governance-tfstate-lock")
  }
}

generate "provider" {
  path      = "provider.tf"
  if_exists = "overwrite_terragrunt"
  contents  = <<EOF
provider "aws" {
  region = "${local.env.region}"

  default_tags {
    tags = {
      Product     = "agent-governance"
      Environment = "${local.env.environment}"
      ManagedBy   = "terragrunt"
    }
  }
}
EOF
}

inputs = {
  name_prefix = local.env.name_prefix
}
