# Deploy

Reserved for the self-host install of the control plane.

- `helm/` — Helm chart for the control-plane services, PostgreSQL, and Redis. No chart in this scaffold.
- `terragrunt/` — Terragrunt modules for the customer install path (own EKS). No modules in this scaffold.

Image publication is the `release` workflow, which runs on pushes to `main` and on version tags. It does not run on pull requests, and the scaffold jobs do not push images or create tags. A later install package fills those jobs in and widens their permissions on purpose. Both workflows currently set `permissions: contents: read`.
