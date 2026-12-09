# Auth0 configuration as code for the agent-governance product.
# Applying needs an Auth0 tenant the user creates, and a Management API
# client whose credentials are read from AUTH0_CLIENT_ID/AUTH0_CLIENT_SECRET.
# Nothing here works on a paid-only feature.

locals {
  product_roles = {
    admin    = "Manages policy, spend budgets, kill switch, and accounts."
    approver = "Decides held approvals."
    viewer   = "Reads inventory, policy, spend, and approvals."
    auditor  = "Reads, verifies, and exports the audit log."
  }
}

resource "auth0_tenant" "this" {
  friendly_name         = "Agent Governance (${var.environment})"
  session_lifetime      = 24
  idle_session_lifetime = 8
  # Universal Login looks users up here, not in the tenant's default database.
  default_directory = auth0_connection.db.name

  # New tenants enable every connection (including the open-signup default
  # database and Google) on every new client. Clients get only what we grant.
  flags {
    enable_client_connections = false
  }
}

resource "auth0_resource_server" "api" {
  name                                            = "agent-governance control plane (${var.environment})"
  identifier                                      = var.api_identifier
  signing_alg                                     = "RS256"
  token_lifetime                                  = var.access_token_lifetime_seconds
  token_lifetime_for_web                          = var.access_token_lifetime_seconds
  allow_offline_access                            = true
  skip_consent_for_verifiable_first_party_clients = true
}

resource "auth0_role" "product" {
  for_each    = local.product_roles
  name        = each.key
  description = each.value
}

# The console renders on the server, so it is a regular web app: tokens stay
# in the server-side session and never reach browser storage.
resource "auth0_client" "console" {
  depends_on = [auth0_tenant.this] # the flag above must be off before the client exists

  name                = "agent-governance console (${var.environment})"
  app_type            = "regular_web"
  is_first_party      = true
  oidc_conformant     = true
  callbacks           = ["${var.console_base_url}/auth/callback"]
  allowed_logout_urls = ["${var.console_base_url}/login"]
  web_origins         = [var.console_base_url]
  grant_types         = ["authorization_code", "refresh_token"]

  jwt_configuration {
    alg = "RS256"
  }

  refresh_token {
    rotation_type                = "rotating"
    expiration_type              = "expiring"
    token_lifetime               = 86400
    idle_token_lifetime          = 28800
    infinite_token_lifetime      = false
    infinite_idle_token_lifetime = false
    leeway                       = 0
  }
}

resource "auth0_client_credentials" "console" {
  client_id             = auth0_client.console.client_id
  authentication_method = "client_secret_post"
}

resource "auth0_client" "m2m" {
  depends_on = [auth0_tenant.this] # the flag above must be off before the client exists

  for_each        = var.m2m_clients
  name            = "agent-governance ${each.key} (${var.environment})"
  description     = each.value.description
  app_type        = "non_interactive"
  is_first_party  = true
  oidc_conformant = true
  grant_types     = ["client_credentials"]
  client_metadata = {
    tenant_id = each.value.tenant_id
    roles     = join(",", each.value.roles)
  }

  jwt_configuration {
    alg = "RS256"
  }
}

resource "auth0_client_credentials" "m2m" {
  for_each              = var.m2m_clients
  client_id             = auth0_client.m2m[each.key].client_id
  authentication_method = "client_secret_post"
}

resource "auth0_client_grant" "m2m" {
  for_each  = var.m2m_clients
  client_id = auth0_client.m2m[each.key].client_id
  audience  = auth0_resource_server.api.identifier
  scopes    = []
}

# Email + password only. Signup is off: users are provisioned by an admin
# (see auth/RUNBOOK.md) so every user has a product tenant in app_metadata.
resource "auth0_connection" "db" {
  name     = "agent-governance-users"
  strategy = "auth0"

  options {
    password_policy        = "good"
    brute_force_protection = true
    disable_signup         = true
  }
}

resource "auth0_connection_clients" "db" {
  connection_id   = auth0_connection.db.id
  enabled_clients = [auth0_client.console.client_id]
}

resource "auth0_attack_protection" "this" {
  brute_force_protection {
    enabled      = true
    max_attempts = 10
    mode         = "count_per_identifier_and_ip"
    shields      = ["block", "user_notification"]
  }

  breached_password_detection {
    enabled = true
    method  = "standard"
    shields = ["block"]
  }
}

resource "auth0_action" "post_login" {
  name    = "agent-governance-claims"
  runtime = "node22"
  deploy  = true
  code    = file("${path.module}/actions/post-login.js")

  supported_triggers {
    id      = "post-login"
    version = "v3"
  }
}

resource "auth0_trigger_actions" "post_login" {
  trigger = "post-login"

  actions {
    id           = auth0_action.post_login.id
    display_name = auth0_action.post_login.name
  }
}

resource "auth0_action" "credentials_exchange" {
  name    = "agent-governance-m2m-claims"
  runtime = "node22"
  deploy  = true
  code    = file("${path.module}/actions/credentials-exchange.js")

  secrets {
    name  = "API_IDENTIFIER"
    value = var.api_identifier
  }

  supported_triggers {
    id      = "credentials-exchange"
    version = "v2"
  }
}

resource "auth0_trigger_actions" "credentials_exchange" {
  trigger = "credentials-exchange"

  actions {
    id           = auth0_action.credentials_exchange.id
    display_name = auth0_action.credentials_exchange.name
  }
}
