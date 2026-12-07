#!/usr/bin/env bash
# Fails when gitleaks finds a hardcoded secret in the tree or in git history.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
gitleaks detect --source . --redact --config .gitleaks.toml --exit-code 1
