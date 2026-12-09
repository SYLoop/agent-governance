// Adds tenant and role claims to machine-to-machine tokens for the product API
// from the client's metadata (set by Terraform). A client with no tenant gets
// no product API token. Tokens for other audiences (the Management API used by
// Terraform itself) pass through untouched.
exports.onExecuteCredentialsExchange = async (event, api) => {
  const audience = event.resource_server && event.resource_server.identifier;
  if (audience !== event.secrets.API_IDENTIFIER) return;
  const md = (event.client && event.client.metadata) || {};
  if (typeof md.tenant_id !== "string" || md.tenant_id === "") {
    api.access.deny("invalid_request", "client has no product tenant");
    return;
  }
  const roles = String(md.roles || "").split(",").map((r) => r.trim()).filter(Boolean);
  api.accessToken.setCustomClaim("tenant_id", md.tenant_id);
  api.accessToken.setCustomClaim("https://agent-governance/roles", roles);
};
