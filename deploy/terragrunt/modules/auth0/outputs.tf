output "api_identifier" {
  description = "AUTH_AUDIENCE for the control plane, console, and federation edge."
  value       = auth0_resource_server.api.identifier
}

output "console_client_id" {
  description = "OIDC client id of the console."
  value       = auth0_client.console.client_id
}

output "m2m_client_ids" {
  description = "Client ids of the machine-to-machine clients, keyed by name. Secrets stay in Auth0 and the secret store."
  value       = { for k, c in auth0_client.m2m : k => c.client_id }
}
