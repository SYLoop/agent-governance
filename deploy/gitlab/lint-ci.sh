#!/usr/bin/env bash
# Offline checks for .gitlab-ci.yml. Does not start a pipeline and does not
# talk to GitLab. Schema and gitlab-ci-local steps run only when the tool is
# already importable or passed as an argument.
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
cd "$root"

echo "bash -n"
bash -n deploy/gitlab/prelude.sh
bash -n deploy/gitlab/ci-gate.sh
bash -n deploy/gitlab/gitguardian.sh

echo "yaml parse"
python3 - <<'PY'
import sys
from pathlib import Path
import yaml

doc = yaml.safe_load(Path(".gitlab-ci.yml").read_text())
if not isinstance(doc, dict):
    sys.exit("root is not a mapping")
required = [
    "format", "lint", "unit-tests", "integration-tests", "install-e2e", "e2e",
    "live-rig", "perf-smoke", "user-journeys", "secret-scan", "supply-chain",
    "gitguardian", "iac", "ci-gate", "image-push", "tag-bump", "perf",
]
missing = [name for name in required if name not in doc]
if missing:
    sys.exit("missing jobs: " + ", ".join(missing))
reserved = {"stages", "workflow", "default", "variables", "include", "image", "services", "cache"}
extra = sorted(k for k in doc if not str(k).startswith(".") and k not in reserved and k not in required)
if extra:
    sys.exit("unexpected jobs: " + ", ".join(extra))
print("yaml ok", len(required), "jobs")
PY

echo "ci-gate fixtures"
pass=$(mktemp -d)
trap 'rm -rf "$pass"' EXIT
for job in format lint unit-tests integration-tests install-e2e e2e live-rig perf-smoke user-journeys secret-scan supply-chain gitguardian iac; do
	printf 'success\n' >"$pass/$job.txt"
done
sh deploy/gitlab/ci-gate.sh "$pass"
printf 'failed\n' >"$pass/lint.txt"
if sh deploy/gitlab/ci-gate.sh "$pass"; then
	echo "ci-gate accepted a failed job" >&2
	exit 1
fi
echo "ci-gate fixtures ok"

if [[ -n "${GITLAB_CI_SCHEMA:-}" ]]; then
	echo "jsonschema ${GITLAB_CI_SCHEMA}"
	python3 - "$GITLAB_CI_SCHEMA" <<'PY'
import json, sys
from pathlib import Path
import yaml
from jsonschema import Draft7Validator

schema = json.loads(Path(sys.argv[1]).read_text())
doc = yaml.safe_load(Path(".gitlab-ci.yml").read_text())
errors = sorted(Draft7Validator(schema).iter_errors(doc), key=lambda err: list(err.path))
if errors:
    for err in errors:
        path = "/".join(str(part) for part in err.path)
        print(f"{path}: {err.message}", file=sys.stderr)
    sys.exit(1)
print("schema ok", len(errors), "errors")
PY
elif python3 -c 'import jsonschema' 2>/dev/null; then
	echo "jsonschema is installed. Set GITLAB_CI_SCHEMA to a ci.json path to validate."
else
	echo "jsonschema: not installed, schema check skipped"
fi

if command -v gitlab-ci-local >/dev/null 2>&1; then
	echo "gitlab-ci-local is on PATH"
else
	echo "gitlab-ci-local: not on PATH"
fi
