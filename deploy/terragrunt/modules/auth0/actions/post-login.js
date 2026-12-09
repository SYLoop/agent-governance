// Adds the product's tenant and role claims to tokens. The control plane
// trusts only these claims. A user with no product tenant cannot sign in.
exports.onExecutePostLogin = async (event, api) => {
  const tenant = event.user && event.user.app_metadata && event.user.app_metadata.tenant_id;
  if (typeof tenant !== "string" || tenant === "") {
    api.access.deny("This account has no product tenant. Ask an admin to provision it.");
    return;
  }
  const roles = (event.authorization && event.authorization.roles) || [];
  api.accessToken.setCustomClaim("tenant_id", tenant);
  api.accessToken.setCustomClaim("https://agent-governance/roles", roles);
  api.idToken.setCustomClaim("tenant_id", tenant);
  api.idToken.setCustomClaim("https://agent-governance/roles", roles);
};
