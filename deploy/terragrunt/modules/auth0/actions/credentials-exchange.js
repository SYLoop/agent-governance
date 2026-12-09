// Adds tenant and role claims to machine-to-machine tokens from the client's
// metadata (set by Terraform). A client with no tenant gets no token.
exports.onExecuteCredentialsExchange = async (event, api) => {
  const md = (event.client && event.client.metadata) || {};
  if (typeof md.tenant_id !== "string" || md.tenant_id === "") {
    api.access.deny("invalid_request", "client has no product tenant");
    return;
  }
  const roles = String(md.roles || "").split(",").map((r) => r.trim()).filter(Boolean);
  api.accessToken.setCustomClaim("tenant_id", md.tenant_id);
  api.accessToken.setCustomClaim("roles", roles);
};
