# Auth0 tenant configuration. State shares the S3 backend; the provider is
# Auth0, not AWS. Applying waits for the user to create the Auth0 tenant and a
# Management API client (AUTH0_CLIENT_ID / AUTH0_CLIENT_SECRET in the shell).
include "root" {
  path   = find_in_parent_folders("root.hcl")
  expose = true
}

terraform {
  source = "../../../modules/auth0"
}

generate "provider" {
  path      = "provider.tf"
  if_exists = "overwrite_terragrunt"
  contents  = <<PROVIDER
provider "auth0" {
  domain = "${include.root.locals.env.auth0_domain}"
}
PROVIDER
}

inputs = {
  environment      = include.root.locals.env.environment
  api_identifier   = include.root.locals.env.auth0_api_identifier
  console_base_url = include.root.locals.env.console_base_url
  m2m_clients      = include.root.locals.env.auth0_m2m_clients
}
