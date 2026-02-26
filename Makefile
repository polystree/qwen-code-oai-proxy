.PHONY: lint fmt fmt-check build test run vet clean

# ── Formatting ─────────────────────────────────────────────
fmt: ## Format all Go files
	gofumpt -l -w .
	goimports -local github.com/polystree/qwen-code-oai-proxy -w .

fmt-check: ## Check formatting (CI-friendly, no writes)
	@test -z "$$(gofumpt -l .)" || (echo "Files need gofumpt:" && gofumpt -l . && exit 1)
	@test -z "$$(goimports -local github.com/polystree/qwen-code-oai-proxy -l .)" || \
		(echo "Files need goimports:" && goimports -local github.com/polystree/qwen-code-oai-proxy -l . && exit 1)

# ── Linting ────────────────────────────────────────────────
lint: ## Run golangci-lint
	golangci-lint run ./...

lint-fix: ## Run golangci-lint with auto-fix
	golangci-lint run --fix ./...

# ── Build & Test ───────────────────────────────────────────
build: ## Build the qwen-proxy binary
	go build -o qwen-proxy ./cmd/qwen-proxy

run: ## Run the proxy server
	go run ./cmd/qwen-proxy

run-auth: ## Run auth management (e.g. make run-auth ARGS="list")
	go run ./cmd/qwen-proxy auth $(ARGS)

run-migrate: ## Import legacy ~/.qwen/ creds into the database
	go run ./cmd/qwen-proxy migrate

vet: ## Run go vet
	go vet ./...

test: ## Run all tests
	go test -race -count=1 ./...

# ── Combined ───────────────────────────────────────────────
check: fmt-check lint vet test ## Full CI check: format, lint, vet, test

fix: fmt lint-fix ## Auto-fix: format + lint auto-fixes

clean: ## Remove build artifacts
	go clean ./...

# ── Help ───────────────────────────────────────────────────
help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-15s\033[0m %s\n", $$1, $$2}'
