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
cmd/qwen-proxy/
  main.go       Entry point with subcommands (serve, auth, migrate)
  serve.go      Main HTTP server
  auth.go       OAuth 2.0 device-code flow for linking Qwen accounts
  migrate.go    Migrate accounts from the Node.js version

internal/
  config/       Environment-based configuration
  handlers/     HTTP handlers (chat, health, auth, models, websearch)
  httputil/     Shared HTTP helpers & error responses
  mcp/          Model Context Protocol (SSE + JSON-RPC 2.0)
  middleware/   Auth, request logging, panic recovery
  qwen/         Qwen/Dashscope API client & OpenAI-compatible types
  scheduler/    Background token-refresh service
  state/        In-memory state manager with SQLite persistence

pkg/logger/     Structured logging with colored output
```

---

## Getting Started

### 1. Build

Requires **Go 1.22+**.

```bash
# Build single binary
go build -o qwen-proxy ./cmd/qwen-proxy

# Or use make
make build
```

The single binary includes all subcommands:
- `./qwen-proxy serve` — Run the HTTP proxy server (default)
- `./qwen-proxy auth` — Authenticate a new Qwen account
- `./qwen-proxy migrate` — Migrate accounts from Node.js version

### 2. Setup Accounts

#### Option A: Migrate from Node.js
If you previously used the Node.js version and have accounts in `~/.qwen/`:

```bash
DATA_DIR=./data ./qwen-proxy migrate
```

#### Option B: Add New Account
```bash
DATA_DIR=./data ./qwen-proxy auth
```
Follow the URL/QR code printed in the terminal to authenticate.

---

## Running the Proxy

```bash
DATA_DIR=./data ./qwen-proxy serve
```

Or simply:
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

### Subcommands

| Command | Description |
|---------|-------------|
| `serve` | Run the HTTP proxy server (default if no command specified) |
| `auth` | Authenticate a new Qwen account using device-code flow |
| `migrate` | Migrate accounts from the Node.js version |
| `help` | Show help for all available commands |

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
