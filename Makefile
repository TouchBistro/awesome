.DEFAULT_GOAL = build

# Get all dependencies
setup:
	go mod tidy
.PHONY: setup

# clean all build artifacts
clean:
	rm -rf dist
	rm -rf coverage
	rm -rf ./codegen/clients
.PHONY: clean

# build source
build:
	go build ./...
.PHONY: build

# compile every generated client against go.mod (./... skips _-prefixed dirs)
# (skipped until the first generated bump adds internal/compat and the service modules)
build-clients:
	@if [ -d internal/compat ]; then go build -tags compat ./internal/compat; \
	else echo "internal/compat not generated yet; skipping client build"; fi
.PHONY: build-clients

# offline tests for the client generator
test-codegen:
	go test -tags codegen ./codegen/
.PHONY: test-codegen

# regenerate clients at the newest aws-sdk-go-v2 release and bump go.mod
# (dry run by default; CI sets DRY_RUN=0 to push and open the bot PR)
sdk-bump:
	./scripts/sdk-bump.sh
.PHONY: sdk-bump

# Run the linter
lint:
	$(shell go env GOPATH)/bin/golangci-lint --concurrency 4 --timeout 10m run ./...
.PHONY: lint

# Run tests and collect coverage data
test:
	mkdir -p coverage
	go test -coverpkg=./... -coverprofile=coverage/coverage.txt ./...
	go tool cover -html=coverage/coverage.txt -o coverage/coverage.html
.PHONY: test

# Run tests and print coverage data to stdout
test-ci:
	mkdir -p coverage
	go test -coverpkg=./... -coverprofile=coverage/coverage.txt ./...
	go tool cover -func=coverage/coverage.txt
.PHONY: test-ci