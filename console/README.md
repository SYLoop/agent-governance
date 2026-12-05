# Console

Reserved for the product web UI (fleet inventory, sessions, policy, approvals, spend, audit search/export).

This scaffold does not build the UI. Console roles are the four values in `contracts/rbac`: `admin`, `approver`, `viewer`, `auditor`. The UI package should import that module instead of declaring its own role list.

Backstage is not the product console. A Backstage plugin is out of scope for the MVP.
