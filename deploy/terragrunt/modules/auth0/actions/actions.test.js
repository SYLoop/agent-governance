// node --test deploy/terragrunt/modules/auth0/actions
const test = require("node:test");
const assert = require("node:assert");
const { onExecutePostLogin } = require("./post-login.js");
const { onExecuteCredentialsExchange } = require("./credentials-exchange.js");

function fakeApi() {
  const calls = { access: [], idToken: {}, denied: null };
  return {
    calls,
    accessToken: { setCustomClaim: (k, v) => calls.access.push([k, v]) },
    idToken: { setCustomClaim: (k, v) => { calls.idToken[k] = v; } },
    access: { deny: (...args) => { calls.denied = args; } },
  };
}

test("post-login adds tenant_id and roles", async () => {
  const api = fakeApi();
  await onExecutePostLogin({ user: { app_metadata: { tenant_id: "t-1" } }, authorization: { roles: ["viewer"] } }, api);
  assert.deepStrictEqual(api.calls.access, [["tenant_id", "t-1"], ["https://agent-governance/roles", ["viewer"]]]);
  assert.strictEqual(api.calls.denied, null);
});

test("post-login with no roles issues an empty roles claim", async () => {
  const api = fakeApi();
  await onExecutePostLogin({ user: { app_metadata: { tenant_id: "t-1" } } }, api);
  assert.deepStrictEqual(api.calls.access, [["tenant_id", "t-1"], ["https://agent-governance/roles", []]]);
});

test("post-login denies a user without a product tenant", async () => {
  for (const user of [{}, { app_metadata: {} }, { app_metadata: { tenant_id: "" } }, { app_metadata: { tenant_id: 7 } }]) {
    const api = fakeApi();
    await onExecutePostLogin({ user, authorization: { roles: ["admin"] } }, api);
    assert.ok(api.calls.denied, JSON.stringify(user));
    assert.deepStrictEqual(api.calls.access, []);
  }
});

const forApi = { secrets: { API_IDENTIFIER: "https://api.test" }, resource_server: { identifier: "https://api.test" } };

test("credentials-exchange adds claims from client metadata", async () => {
  const api = fakeApi();
  await onExecuteCredentialsExchange({ ...forApi, client: { metadata: { tenant_id: "t-2", roles: "service, viewer" } } }, api);
  assert.deepStrictEqual(api.calls.access, [["tenant_id", "t-2"], ["https://agent-governance/roles", ["service", "viewer"]]]);
});

test("credentials-exchange denies a client without a tenant", async () => {
  const api = fakeApi();
  await onExecuteCredentialsExchange({ ...forApi, client: { metadata: { roles: "service" } } }, api);
  assert.deepStrictEqual(api.calls.denied, ["invalid_request", "client has no product tenant"]);
  assert.deepStrictEqual(api.calls.access, []);
});

test("credentials-exchange leaves other audiences alone", async () => {
  // The Terraform client asks for Management API tokens and has no product tenant.
  const api = fakeApi();
  await onExecuteCredentialsExchange({ secrets: { API_IDENTIFIER: "https://api.test" }, resource_server: { identifier: "https://tenant.auth0.com/api/v2/" }, client: { metadata: {} } }, api);
  assert.strictEqual(api.calls.denied, null);
  assert.deepStrictEqual(api.calls.access, []);
});
