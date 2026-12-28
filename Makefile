.PHONY: fmt fmt-check lint test integration e2e install-e2e live-rig live-full perf-smoke journeys ci iac datastore-lab

GO_FILES := $(shell find . -name '*.go' -not -path './.git/*' -not -path './.cache/*')

fmt:
	gofmt -w $(GO_FILES)

fmt-check:
	@unformatted="$$(gofmt -l $(GO_FILES))"; \
	if [ -n "$$unformatted" ]; then \
		printf '%s\n' "$$unformatted"; \
		echo "run make fmt"; \
		exit 1; \
	fi

# The workspace root is not a module, and a parent directory of several
# modules is not a package pattern. Lint and test each module in go.work.
lint:
	@set -eu; \
	for dir in $$(go list -m -f '{{.Dir}}'); do \
		echo "lint $$dir"; \
		(cd "$$dir" && golangci-lint run --build-tags integration ./...); \
	done

test:
	@set -eu; \
	for dir in $$(go list -m -f '{{.Dir}}'); do \
		echo "test $$dir"; \
		(cd "$$dir" && go test ./...); \
	done

integration:
	@set -eu; \
	if [ -z "$${GOVERNANCE_TEST_DATABASE_URL:-}" ]; then \
		echo "GOVERNANCE_TEST_DATABASE_URL is required" >&2; \
		exit 1; \
	fi; \
	for dir in $$(go list -m -f '{{.Dir}}'); do \
		echo "integration $$dir"; \
		(cd "$$dir" && go test -tags integration -count=1 ./...); \
	done

ci: fmt-check lint test

# Browser walkthroughs. Needs GOVERNANCE_TEST_DATABASE_URL and Node.
# The seed wipes that database. Playwright installs Chromium on first run.
e2e:
	@set -eu; \
	if [ -z "$${GOVERNANCE_TEST_DATABASE_URL:-}" ]; then \
		echo "GOVERNANCE_TEST_DATABASE_URL is required" >&2; \
		exit 1; \
	fi; \
	cd console/e2e && npm ci && npx playwright install --with-deps chromium && npx playwright test

install-e2e:
	bash deploy/e2e/install_and_enrol.sh

# Credential-free harness rig. Installs or detects each harness, enrols an
# endpoint, and skips model calls. Needs PostgreSQL, Go, Node, and network
# for the harness installers. Does not read API keys.
live-rig:
	@set -eu; \
	if [ -z "$${GOVERNANCE_TEST_DATABASE_URL:-}" ]; then \
		echo "GOVERNANCE_TEST_DATABASE_URL is required" >&2; \
		exit 1; \
	fi; \
	go run ./testrig/cmd/live-rig --level credential-free --install --out testrig/out

# Full live level. Credentials come from the environment or
# GOVERNANCE_LIVE_CREDENTIALS (mode 0600). A skipped model check fails this target.
live-full:
	@set -eu; \
	if [ -z "$${GOVERNANCE_TEST_DATABASE_URL:-}" ]; then \
		echo "GOVERNANCE_TEST_DATABASE_URL is required" >&2; \
		exit 1; \
	fi; \
	go run ./testrig/cmd/live-rig --level live --install --out testrig/out

perf-smoke:
	bash acceptance/perf/smoke.sh

journeys:
	bash acceptance/journeys/operator.sh

# Offline Terragrunt checks. Needs tofu, terragrunt, tflint, trivy, and helm
# on PATH (deploy/terragrunt/scripts/install-tools.sh). Does not call AWS.
iac:
	bash deploy/terragrunt/scripts/install.sh

# WP6 datastore lab. Requires GOVERNANCE_LAB_ADMIN_URL (a Postgres 16
# superuser URL). The password stays in the environment, not in argv.
datastore-lab:
	go run ./ops/datastore/cmd/lab -out ops/datastore/evidence
