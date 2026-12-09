mock_provider "auth0" {}

variables {
  environment      = "dev"
  api_identifier   = "https://api.agent-governance.test"
  console_base_url = "https://console.agent-governance.test"
  m2m_clients = {
    endpoint-agent = {
      description = "Endpoint agent service client"
      tenant_id   = "0b6c6a8e-3f0e-4d7a-9a59-2c3f0f6d9b11"
      roles       = ["service"]
    }
  }
}

run "api_tokens" {
  command = plan

  assert {
    condition     = auth0_resource_server.api.signing_alg == "RS256"
    error_message = "Access tokens must be RS256 so the control plane can verify them with the JWKS."
  }

  assert {
    condition     = auth0_resource_server.api.token_lifetime == 900 && auth0_resource_server.api.token_lifetime_for_web == 900
    error_message = "Access tokens must live 15 minutes."
  }
}

run "console_client" {
  command = plan

  assert {
    condition     = auth0_client.console.app_type == "regular_web" && one(auth0_client.console.refresh_token).rotation_type == "rotating"
    error_message = "The console is a server-side web app with rotating refresh tokens."
  }

  assert {
    condition     = tolist(auth0_client.console.callbacks) == tolist(["https://console.agent-governance.test/auth/callback"])
    error_message = "The callback must be the console's /auth/callback and nothing else."
  }

  assert {
    condition     = !contains(auth0_client.console.grant_types, "password") && !contains(auth0_client.console.grant_types, "implicit")
    error_message = "No password or implicit grant: Universal Login only."
  }
}

run "users_and_roles" {
  command = plan

  assert {
    condition     = one(auth0_connection.db.options).disable_signup == true && one(auth0_connection.db.options).brute_force_protection == true
    error_message = "Signup is off and brute-force protection is on."
  }

  assert {
    condition     = toset(keys(auth0_role.product)) == toset(["admin", "approver", "viewer", "auditor"])
    error_message = "Auth0 roles must match contracts/rbac."
  }

  assert {
    condition     = one(auth0_attack_protection.this.breached_password_detection).enabled == true
    error_message = "Breached password detection must be on."
  }
}

run "m2m" {
  command = plan

  assert {
    condition     = auth0_client.m2m["endpoint-agent"].client_metadata["tenant_id"] == "0b6c6a8e-3f0e-4d7a-9a59-2c3f0f6d9b11" && auth0_client.m2m["endpoint-agent"].client_metadata["roles"] == "service"
    error_message = "M2M client metadata carries the tenant and roles the credentials-exchange Action reads."
  }

  assert {
    condition     = auth0_client_grant.m2m["endpoint-agent"].audience == "https://api.agent-governance.test"
    error_message = "The M2M grant must target the control-plane API."
  }
}

run "rejects_bad_m2m_tenant" {
  command = plan

  variables {
    m2m_clients = {
      bad = {
        description = "no tenant"
        tenant_id   = "not-a-uuid"
        roles       = ["service"]
      }
    }
  }

  expect_failures = [var.m2m_clients]
}

run "rejects_http_console" {
  command = plan

  variables {
    console_base_url = "http://console.example.com"
  }

  expect_failures = [var.console_base_url]
}
