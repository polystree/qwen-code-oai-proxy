# Qwen-to-OpenAI Proxy (Go Edition)

A Go proxy that translates OpenAI-compatible API requests to Qwen's Dashscope backend.

## Features

- **Single Binary** — Runs without external dependencies.
- **SQLite Persistence** — Stores state locally using SQLite.
- **Multi-Account Rotation** — Automatic token refresh, failover, and round-robin scheduling.
- **SSE Streaming** — Supports standard streaming with per-request retry.
- **MCP Support** — Model Context Protocol (SSE + JSON-RPC 2.0) with `web_search` tool.
- **Extended Reasoning** — `enable_thinking` support for models like `qwen3.5-plus` and `qwen3-coder-plus`.
- **Lightweight** — Minimal memory footprint.

---

## Getting Started

### 1. Installation

#### Option A: Quick Install (Recommended)

Run the following command to automatically download and install the latest binary for your OS and architecture:

```bash
curl -sL https://raw.githubusercontent.com/polystree/qwen-code-oai-proxy/main/install.sh | bash
```

> **Note:** The script downloads the correct binary and automatically installs it to `/usr/local/bin/qwen-proxy`, making it globally available in your system path. You may be prompted for your `sudo` password.

#### Option B: Docker (Containerized)

You can run the proxy completely containerized using Docker. This avoids needing to install Go or the binary on your host machine.

Since the Docker image is not yet published to a registry, you must clone the repository and build it locally first:

```bash
# 1. Clone the repository
git clone https://github.com/polystree/qwen-code-oai-proxy.git
cd qwen-code-oai-proxy

# 2. Build the Docker image
docker build -t qwen-proxy .

# 3. Run the container (binding port 8080 and mounting the data directory)
docker run -d \
  -p 8080:8080 \
  -v $(pwd)/data:/data \
  --name qwen-proxy \
  qwen-proxy:latest
```
*(Make sure to adjust the port mapping or volume path if needed. The local SQLite database `state.db` will be stored in your `./data` directory to persist accounts across container restarts).*

#### Option C: Download Pre-compiled Binary

Download the latest binary for your operating system from the [Releases](../../releases/latest) page.

1. Download and extract the archive for your OS.
2. Move the binary to a directory in your `$PATH`.

```bash
# Example for Linux amd64
curl -sL https://github.com/polystree/qwen-code-oai-proxy/releases/latest/download/qwen-code-oai-proxy_Linux_x86_64.tar.gz | tar xz
sudo mv qwen-proxy /usr/local/bin/
```

#### Option D: Build from Source

Requires **Go 1.22+**.

```bash
go build -o qwen-proxy ./cmd/qwen-proxy
```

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

### Environment Variables

Because the binary is installed globally in your `$PATH`, you can run `qwen-proxy` from anywhere. The binary automatically looks for a `.env` file in the **current directory you run the command from**.

For the best experience:
1. Create a dedicated folder (e.g., `mkdir ~/qwen-proxy`)
2. Place your `.env` file in that folder
3. Always run the `qwen-proxy` command from inside that folder

*(If you run it as a Linux background service, you can specify the exact path using the `EnvironmentFile=/path/to/.env` directive in your `systemd` config).*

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
| `serve` | Run the HTTP proxy server (default) |
| `auth` | Authenticate a new Qwen account using device-code flow |
| `migrate` | Migrate accounts from the Node.js version |
| `help` | Show help |

---

## API Endpoints

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/health` | System status and account health |
| `GET` | `/v1/models` | List available Qwen models |
| `POST` | `/v1/chat/completions` | OpenAI-compatible chat API |
| `POST` | `/v1/messages` | Anthropic compatible endpoint |
| `GET` | `/mcp` | MCP SSE connection |
| `POST` | `/mcp` | MCP JSON-RPC dispatch |
