# Local state on purpose. This unit creates the bucket that every other
# unit uses, so it cannot store its own state in that bucket.
# Apply only after an AWS login. This repository does not run apply.

terraform {
  source = "../modules/state-backend"
}

locals {
  default_tags = merge({
    Product   = "agent-governance"
    Component = "tfstate"
    ManagedBy = "terragrunt"
  }, jsondecode(get_env("TG_EXTRA_TAGS", "{}")))
}

remote_state {
  backend = "local"
  generate = {
    path      = "backend.tf"
    if_exists = "overwrite_terragrunt"
  }
  config = {
    path = "${get_terragrunt_dir()}/terraform.tfstate"
  }
}

generate "provider" {
  path      = "provider.tf"
  if_exists = "overwrite_terragrunt"
  contents  = <<EOF
provider "aws" {
  region = "${get_env("TG_STATE_REGION", "us-east-1")}"

  default_tags {
    tags = ${jsonencode(local.default_tags)}
  }
}
EOF
}

inputs = {
  name_prefix     = "ag-tfstate"
  bucket_name     = get_env("TG_STATE_BUCKET", "agent-governance-tfstate-placeholder")
  lock_table_name = get_env("TG_STATE_LOCK_TABLE", "agent-governance-tfstate-lock")
  ephemeral       = get_env("TG_EPHEMERAL", "false") == "true"
}
