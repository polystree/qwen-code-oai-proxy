# Qwen-to-OpenAI Proxy (Go Edition)

A production-grade, high-performance Go proxy that translates OpenAI-compatible API requests to Qwen's Dashscope backend.

## Features

- **Zero-Dependency Single Binary** — Pure Go, no CGo; compiles to a single static binary.
- **SQLite Persistence** — Atomic commits via WAL mode; no file corruption.
- **Multi-Account Rotation** — Automatic token refresh, failover, and round-robin scheduling.
- **Native SSE Streaming** — Efficient, standard-library `bufio.Scanner` implementation with per-request retry.
- **MCP Support** — Model Context Protocol (SSE + JSON-RPC 2.0) with `web_search` tool.
- **Extended Reasoning** — `enable_thinking` support for capable models (`qwen3.5-plus`, `qwen3-coder-plus`).
- **Low Footprint** — Typically <15 MB RAM.

---

## Architecture

```
cmd/
  auth/         OAuth 2.0 device-code flow for linking Qwen accounts
  migrate/      Migrate accounts from the Node.js version
  proxy/        Main HTTP server

internal/
  config/       Environment-based configuration
  handlers/     HTTP handlers (chat, health, auth, models, websearch)
  httputil/     Shared HTTP helpers & error responses
  mcp/          Model Context Protocol (SSE + JSON-RPC 2.0)
  middleware/   Auth, request logging, panic recovery
  qwen/         Qwen/Dashscope API client & OpenAI-compatible types
  scheduler/    Background token-refresh service
  state/        In-memory state manager with SQLite persistence
```

---

## Getting Started

### 1. Build

Requires **Go 1.22+**.

```bash
# Build all binaries at once
make build

# Or build individually
go build -o qwen-proxy  ./cmd/proxy
go build -o qwen-auth   ./cmd/auth
go build -o qwen-migrate ./cmd/migrate
```

### 2. Setup Accounts

#### Option A: Migrate from Node.js
If you previously used the Node.js version and have accounts in `~/.qwen/`:

```bash
DATA_DIR=./data ./qwen-migrate
```

#### Option B: Add New Account
```bash
DATA_DIR=./data ./qwen-auth
```
Follow the URL/QR code printed in the terminal to authenticate.

---

## Running the Proxy

```bash
DATA_DIR=./data ./qwen-proxy
```

### Environment Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `DATA_DIR` | `data` | Directory for SQLite database (`state.db`) |
| `PORT` | `8080` | Listening port |
| `HOST` | `localhost` | Bind address (`0.0.0.0` for all interfaces) |
| `API_KEY` | *(none)* | Comma-separated keys for client authentication |
| `ROUND_ROBIN` | `false` | Enable round-robin account rotation |
| `DEBUG_LOG` | `false` | Enable verbose request logging |

---

## API Endpoints

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/health` | System status and account health |
| `GET` | `/v1/models` | List available Qwen models |
| `POST` | `/v1/chat/completions` | OpenAI-compatible chat API (streaming & non-streaming) |
| `GET` | `/mcp` | MCP SSE connection |
| `POST` | `/mcp` | MCP JSON-RPC dispatch |

---

## Development

### Makefile Targets

```bash
make fmt          # Format with gofumpt + goimports
make lint         # Run golangci-lint
make vet          # Run go vet
make test         # Run all tests with -race
make check        # Full CI check: fmt-check + lint + vet + test
make fix          # Auto-fix: format + lint fixes
make run          # Run the proxy server
```

### Tests

The project has **85 tests** across 13 test files covering all core packages:

```bash
# Run all tests with race detection
make test

# Run specific package tests
go test -race -count=1 ./internal/qwen/...
go test -race -count=1 ./internal/state/...
```

---

## Deployment (Docker)

```bash
docker build -t qwen-proxy .
docker run -p 8080:8080 -v $(pwd)/data:/data qwen-proxy
```
