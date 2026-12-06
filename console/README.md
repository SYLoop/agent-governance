# Console

Web UI for the self-hosted control plane. It is not Backstage.

Sign-in is a local email and password. Sessions stay in the console process. An OIDC issuer, client id, and redirect URL can be set, and the login page says so; the token exchange is not implemented and cannot create a session. There is no client secret in this package.

Roles are the four names in `contracts/rbac`: `admin`, `approver`, `viewer`, `auditor`. The console does not declare its own role list. Every page and `/api` route checks the role on the server. A viewer who can see a link still cannot call an action the role does not have.

| Permission | admin | approver | viewer | auditor |
|---|---|---|---|---|
| Inventory, MCP, policies, approvals, spend, kill switch (view) | yes | yes | yes | yes |
| Edit or version a policy, ingest an MCP report, engage the kill switch, create an account | yes | no | no | no |
| Approve or deny a hold | no | yes | no | no |
| Audit search, chain verify, export | yes | no | no | no |

Admin is not a superuser. Only an approver decides a hold. Approver and viewer do not get the audit log. A session that sends another tenant id is refused. A resource id from another tenant is not found.

The console reads endpoints, harnesses, policies, and the hash-chained audit log from the control-plane database. MCP inventory rows, approval holds, and the kill switch are console-local. Allowlist decisions and endpoint enforcement exist on main, and this process does not call them. Decisions and kill-switch changes are still appended to the real audit chain. Spend calls `contracts/spend.Reader` when one is wired; otherwise the page says this process has no ledger and amounts are not metered.

`console/cmd/console` listens on `CONSOLE_HTTP_ADDR` (default `127.0.0.1:8088`). It needs `GOVERNANCE_ADMIN_DATABASE_URL` and `GOVERNANCE_APP_DATABASE_URL`, same as the control plane. Optional `CONSOLE_BOOTSTRAP_EMAIL`, `CONSOLE_BOOTSTRAP_PASSWORD`, and `CONSOLE_BOOTSTRAP_TENANT` create the first admin. Optional `CONSOLE_OIDC_ISSUER`, `CONSOLE_OIDC_CLIENT_ID`, and `CONSOLE_OIDC_REDIRECT_URL` only advertise OIDC. `CONSOLE_COOKIE_SECURE=1` marks the session cookie Secure.

`CONSOLE_E2E_SEED=1` wipes that database and loads the browser-test fixture. Do not set it on a database you need to keep.

Reports: `BUILD-REPORT.md`, `TEST-REPORT.md`, and `reports/screenshots/`.
