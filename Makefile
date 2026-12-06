.PHONY: fmt fmt-check lint test ci

GO_FILES := $(shell find . -name '*.go' -not -path './.git/*')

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
