# Go Codebase Review: `qwen-code-oai-proxy-go`

> **Reviewer**: AI Code Review (opus-4.6)
> **Date**: 2026-02-24
> **Scope**: Full codebase — architecture, code quality, security, concurrency, testing, build
> **Verdict**: **Promising foundation with significant gaps in safety, testing, and production-readiness**

---

## Table of Contents

1. [Executive Summary](#executive-summary)
2. [Architecture & Package Organization](#architecture--package-organization)
3. [Strengths](#strengths)
4. [Critical Issues](#critical-issues)
5. [Major Issues](#major-issues)
6. [Minor Issues & Nits](#minor-issues--nits)
7. [Security Concerns](#security-concerns)
8. [Concurrency Review](#concurrency-review)
9. [Testing Assessment](#testing-assessment)
10. [Build & Deployment](#build--deployment)
11. [Recommendations Summary](#recommendations-summary)

---

## Executive Summary

The Go rewrite of `qwen-code-oai-proxy` is a well-structured OpenAI-compatible proxy for Qwen's API. It follows Go's standard project layout (`cmd/`, `internal/`, `pkg/`) and has a clean dependency footprint (only `modernc.org/sqlite` as a direct dependency). The code is readable and demonstrates good understanding of Go idioms in places (PKCE auth flow, per-account locking with double-check, WAL-mode SQLite).

However, significant issues exist across **safety** (no request body limits, timing attack surface), **reliability** (streaming retry corruption, data loss on crash, no periodic state flush), **testing** (2 test files, ~130 lines of tests total for ~2,000 lines of source), and **production hardening** (no metrics, no request tracing, middleware breaks SSE). These need to be addressed before the codebase is production-ready.

---

## Architecture & Package Organization

```
qwen-code-oai-proxy-go/
├── cmd/
│   ├── proxy/main.go        # HTTP server entry point
│   ├── auth/main.go         # CLI for device-code OAuth
│   └── migrate/main.go      # Legacy JSON → SQLite migration
├── internal/
│   ├── config/              # Env-based configuration
│   ├── handlers/            # HTTP handler functions
│   ├── mcp/                 # MCP-over-SSE + JSON-RPC
│   ├── middleware/          # Auth, logging, recovery
│   ├── qwen/               # Qwen API client + auth
│   ├── scheduler/          # Background token rotation
│   └── state/              # In-memory state + SQLite persistence
└── pkg/
    └── logger/             # Thin slog wrapper
```

**Verdict**: Layout is clean and idiomatic. `internal/` correctly protects implementation details. `pkg/logger` is borderline — it's 18 lines and could live in `internal/`.

---

## Strengths

### ✅ Minimal Dependencies
Only one direct dependency (`modernc.org/sqlite` — pure Go, no CGO required). This is excellent for cross-compilation, Docker images, and security surface area.

### ✅ Clean OAuth/PKCE Implementation
`qwen/auth.go` correctly implements device-code OAuth 2.0 with PKCE S256 challenge. The cryptographic operations are sound: 32-byte random verifier, SHA-256 hash, base64url encoding.

### ✅ Smart Token Refresh Strategy
Per-account locking with double-check pattern prevents thundering herd on token refresh. The `TokenRotator` proactively refreshes tokens expiring within 30 minutes. This is well-designed.

### ✅ Good Error Wrapping
`cmd/migrate/main.go` demonstrates proper `fmt.Errorf("%w", err)` usage. The migration CLI overall is the cleanest code in the repo.

### ✅ SQLite Configuration
WAL mode + NORMAL sync + MaxOpenConns=1 is the correct recipe for SQLite in a server context. Schema uses `IF NOT EXISTS` for safe re-runs.

### ✅ Proper Graceful Shutdown
The proxy `main.go` handles `SIGINT`/`SIGTERM`, uses a 15-second shutdown timeout, and flushes state before exit.

---

## Critical Issues

### 🔴 C1: Streaming Retry Can Corrupt Output

**File**: `internal/qwen/client.go` — `ChatCompletions()` retry loop

The retry logic re-calls `doStreamChatCompletions` after a failure, but if the first attempt already streamed partial SSE data to the client, the retry will stream *additional* data from a different account. The client receives a concatenation of two partial responses — corrupted output.

**Fix**: For streaming requests, either:
1. Buffer the entire stream before sending (defeats the purpose of streaming), or
2. **Don't retry streaming requests** — return the error and let the client retry, or
3. Use a `sentFirstByte` flag and skip retry if data was already sent.

### 🔴 C2: In-Memory State Lost on Crash

**File**: `internal/state/state.go`

All request counts, token usage, and account credentials changes live in memory. `Flush()` is only called on graceful shutdown and after auth operations. A process crash, OOM kill, or `kill -9` loses all data since the last flush.

**Fix**: Add periodic flush (e.g., every 60 seconds) via a background goroutine, similar to `TokenRotator`.

### 🔴 C3: Logger Middleware Breaks SSE Streaming

**File**: `internal/middleware/logger.go`

`statusRecorder` wraps `http.ResponseWriter` but does not implement `http.Flusher`. Since SSE requires `Flusher.Flush()` after each event, the streaming `/v1/chat/completions` and `/mcp` endpoints will fail or buffer indefinitely when the logger middleware is active.

**Fix**: Add `Flush()` method to `statusRecorder`:
```go
func (r *statusRecorder) Flush() {
    if f, ok := r.ResponseWriter.(http.Flusher); ok {
        f.Flush()
    }
}
```

---

## Major Issues

### 🟠 M1: No Request Body Size Limits — DoS Vector

**Files**: All handlers, `mcp/handler.go`

Every `json.NewDecoder(r.Body).Decode()` and `io.ReadAll(r.Body)` reads unbounded input. An attacker can send a multi-GB request body to exhaust memory.

**Fix**: Wrap request bodies with `http.MaxBytesReader`:
```go
r.Body = http.MaxBytesReader(w, r.Body, 1<<20) // 1 MB limit
```

### 🟠 M2: Stream Boolean Can't Be Explicitly Disabled

**File**: `internal/handlers/chat.go`, line 48

```go
if !req.Stream && cfg.Stream {
    req.Stream = true
}
```

Since `Stream` is a bare `bool` (not `*bool`), the client cannot explicitly set `stream: false` when `cfg.Stream` is `true`. An unset field and an explicit `false` are indistinguishable.

**Fix**: Change `Stream` to `*bool` in the request type and check for nil vs explicit false.

### 🟠 M3: `ListAccounts` Returns Mutable Internal Pointers

**File**: `internal/state/state.go`

`ListAccounts()` returns `[]*AccountCredentials` pointing to the same objects in the internal map. External callers can mutate account state without holding locks, causing data races.

**Fix**: Return deep copies of each account, or return value types (`[]AccountCredentials`).

### 🟠 M4: MCP Session Leak

**File**: `internal/mcp/handler.go`

Sessions are stored in `sync.Map` and only cleaned up via `defer` when the SSE goroutine ends (triggered by context cancellation). If the HTTP connection drops without proper close signaling, sessions may accumulate. There's no session timeout or periodic cleanup.

**Fix**: Add a `lastSeen` timestamp and a cleanup goroutine, or set a maximum session TTL.

### 🟠 M5: No `context.Context` Propagation on External HTTP Calls

**File**: `internal/qwen/client.go`, `internal/qwen/auth.go`

HTTP requests to the Qwen API use `http.NewRequest` without context. A cancelled client request won't cancel the upstream Qwen call. The 5-minute global `http.Client` timeout is a blunt instrument.

**Fix**: Use `http.NewRequestWithContext(ctx, ...)` throughout. Derive contexts from the incoming request with appropriate timeouts.

### 🟠 M6: Duplicate `writeError` Functions

**Files**: `internal/handlers/helpers.go`, `internal/middleware/auth.go`

Two separate `writeError` implementations exist with slightly different signatures. This will diverge over time and confuse contributors.

**Fix**: Export `handlers.WriteError` and use it in middleware, or extract to a shared utility.

---

## Minor Issues & Nits

| # | File | Issue |
|---|------|-------|
| N1 | `handlers/helpers.go` | `writeJSON` ignores `json.Encode` error with `_ = json.NewEncoder(w).Encode(data)`. If encoding fails (e.g., chan/func in data), the client gets an empty/partial response with a 200 OK status. |
| N2 | `handlers/health.go` | Uses `map[string]interface{}` for health response. Should use a typed struct for compile-time safety. |
| N3 | `handlers/websearch.go` | Writes `Content-Type` and status manually instead of using `writeJSON` — inconsistent with rest of codebase. |
| N4 | `qwen/client.go` | `readAPIError` ignores `json.Decode` error (line ~404), falling back to status text. Should log decode failure. |
| N5 | `qwen/client.go` | `WebSearch` ignores `json.Marshal` error with `_ =`. |
| N6 | `qwen/client.go` | `isAuthFatalError` uses fragile substring match (`strings.Contains(msg, "invalid")`) to detect fatal errors. |
| N7 | `mcp/handler.go` | `randHex` ignores `rand.Read` error (line 86). Should check error. |
| N8 | `config/config.go` | `getBool`/`getInt`/`getFloat`/`getMillis` silently return defaults on parse errors without any logging. |
| N9 | `config/config.go` | Config struct is fully exported and mutable after `Load()`. Should be read-only (unexported fields + accessor methods, or return by value). |
| N10 | `scheduler/scheduler.go` | `needsRefresh` returns `false` for empty tokens / zero expiry — newly added accounts with no token are skipped silently. |
| N11 | `scheduler/scheduler.go` | Doesn't call `mgr.Flush()` after refreshing tokens — refreshed credentials only persisted on next flush event (graceful shutdown). Compounds issue C2. |
| N12 | `pkg/logger/logger.go` | No JSON output option, no file output, hardcoded `os.Stderr`. Limited utility as a "public" package. |
| N13 | `qwen/auth.go` | HTTP response status codes never checked before JSON decoding responses from Qwen auth endpoints. |
| N14 | `cmd/proxy/main.go` | `srv.Shutdown` error silently discarded with `_ =`. |

---

## Security Concerns

### 🔒 S1: API Key Comparison Vulnerable to Timing Attacks

**File**: `internal/config/config.go` — `IsValidAPIKey()`

```go
func (c *Config) IsValidAPIKey(key string) bool {
    for _, k := range c.APIKeys {
        if k == key { return true }
    }
    return false
}
```

Uses `==` string comparison which short-circuits on first differing byte, leaking key length information through timing side-channels.

**Fix**: Use `crypto/subtle.ConstantTimeCompare` and iterate all keys (don't early-return).

### 🔒 S2: Hardcoded OAuth Client ID

**File**: `internal/config/config.go`

The default `QwenClientID` is hardcoded in source code. This is a client secret equivalent that could be rotated by the provider.

**Mitigation**: Make it a required env var with no default, or document that the default is for development only.

### 🔒 S3: MCP Bypasses Auth Middleware Too Broadly

**File**: `cmd/proxy/main.go`

```go
if strings.HasPrefix(r.URL.Path, "/mcp") ||
   strings.HasPrefix(r.URL.Path, "/auth/") ||
   strings.HasPrefix(r.URL.Path, "/health") {
    next.ServeHTTP(w, r)
    return
}
```

Any path starting with `/mcp` bypasses auth. While MCP has its own auth check, this creates a second implementation that must be kept in sync and could be exploited if new `/mcp*` sub-routes are added.

### 🔒 S4: No Response Body Size Limits on Qwen API Responses

The `readAPIError` function in `client.go` and all auth endpoint responses are read without size limits. A malicious/compromised upstream could send enormous responses.

---

## Concurrency Review

### Well Done
- **Per-account refresh locks** with double-check pattern — prevents thundering herd
- **RWMutex** separation for counters vs credentials — correct granularity
- **Atomic round-robin index** — lock-free account rotation

### Issues
1. **`ListAccounts` returns raw pointers** into the locked map — callers can mutate shared state without holding the lock (data race under `go test -race`)
2. **`AcquireAccountLock`/`ReleaseAccountLock`** is a manual lock/unlock API — easy to forget unlock, should use a callback pattern:
   ```go
   func (m *Manager) WithAccountLock(id string, fn func()) {
       m.acquireAccountLock(id)
       defer m.releaseAccountLock(id)
       fn()
   }
   ```
3. **`http.Client` shared across goroutines** — correct (it's goroutine-safe), but the 5-minute timeout is a global ceiling, not per-request

---

## Testing Assessment

### Current State: **Severely Under-Tested**

| Package | Test File | Tests | Coverage |
|---------|-----------|-------|----------|
| `config` | `config_test.go` | 3 | Defaults, API key, custom port |
| `scheduler` | `scheduler_test.go` | 2 | Constructor, Start/Stop lifecycle |
| **Everything else** | — | 0 | 0% |

### Critical Gaps
- **No handler tests** — the entire HTTP layer is untested
- **No `qwen/client.go` tests** — the most complex file (421 lines) has zero tests
- **No `state/state.go` tests** — concurrent state management with 0% test coverage
- **No integration tests** — no end-to-end verification
- **No mocking infrastructure** — `qwen.Client` is a concrete struct, not an interface, making handler tests difficult

### Recommendations
1. **Define interfaces** for `qwen.Client` and `state.Manager` at the point of use (handlers)
2. Add **table-driven tests** for `ChatCompletions`, account rotation, and token refresh
3. Add **race-condition tests** with `go test -race` for `state.Manager`
4. Add **HTTP handler tests** using `httptest.NewServer` and `httptest.NewRecorder`
5. Add **benchmark tests** for the hot path (chat completions)

---

## Build & Deployment

### Dockerfile
- ✅ Multi-stage build (golang:1.22-alpine → scratch)
- ✅ CGO_ENABLED=0 for static binary
- ✅ Copies CA certificates for TLS
- ⚠️ Uses `scratch` base — no shell for debugging. Consider `alpine` for staging/debug builds.
- ⚠️ Doesn't build `migrate` binary — users can't run migrations in container

### GoReleaser
- ✅ Cross-compiles for linux/darwin/windows × amd64/arm64
- ✅ Strips symbols and uses trimpath
- ⚠️ Doesn't include `migrate` binary in releases

### Missing
- No **Makefile** for common tasks (build, test, lint, run)
- No **CI/CD pipeline** (`.github/workflows/`)
- No **golangci-lint** configuration — linting would catch many of the issues listed above
- No **go generate** directives or code generation

---

## Recommendations Summary

### Priority 1 — Ship Blockers
| # | Action | Effort |
|---|--------|--------|
| C1 | Fix streaming retry corruption | Medium |
| C2 | Add periodic state flush | Low |
| C3 | Implement `http.Flusher` on `statusRecorder` | Low |
| M1 | Add `MaxBytesReader` on all request bodies | Low |
| S1 | Use constant-time key comparison | Low |

### Priority 2 — Reliability
| # | Action | Effort |
|---|--------|--------|
| M2 | Change `Stream` to `*bool` | Low |
| M3 | Deep-copy in `ListAccounts` | Low |
| M5 | Propagate `context.Context` to upstream HTTP calls | Medium |
| N11 | Add `Flush()` call after scheduler token refresh | Low |

### Priority 3 — Code Quality
| # | Action | Effort |
|---|--------|--------|
| M6 | Deduplicate `writeError` | Low |
| N1-N14 | Fix silent error ignoring throughout | Medium |
| — | Add `golangci-lint` config + CI | Medium |
| — | Add Makefile for build/test/lint | Low |

### Priority 4 — Testing
| # | Action | Effort |
|---|--------|--------|
| — | Define interfaces for testability | Medium |
| — | Add handler tests with httptest | Medium |
| — | Add state/manager concurrent tests | Medium |
| — | Add qwen/client tests with mock HTTP | High |
| — | Add integration test suite | High |

---

## Final Verdict

**Grade: C+ (Functional Prototype)**

The codebase successfully implements the core proxy functionality with clean architecture and minimal dependencies. The OAuth/PKCE flow and concurrent token management are well-designed. However, it reads like a "make it work" first pass that hasn't gone through a "make it right" phase. The critical issues around streaming corruption, crash data loss, and broken SSE middleware must be fixed before any production deployment. The near-zero test coverage is the single biggest risk — every refactor or fix is a gamble without test verification.

The good news: the architecture is sound enough that these fixes are incremental, not structural. With 2-3 focused sessions addressing the priorities above, this could become a solid, production-grade proxy.
