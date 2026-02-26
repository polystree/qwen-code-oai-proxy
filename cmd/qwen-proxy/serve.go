package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/polystree/qwen-code-oai-proxy/internal/config"
	"github.com/polystree/qwen-code-oai-proxy/internal/handlers"
	"github.com/polystree/qwen-code-oai-proxy/internal/mcp"
	"github.com/polystree/qwen-code-oai-proxy/internal/middleware"
	"github.com/polystree/qwen-code-oai-proxy/internal/qwen"
	"github.com/polystree/qwen-code-oai-proxy/internal/scheduler"
	"github.com/polystree/qwen-code-oai-proxy/internal/state"
	"github.com/polystree/qwen-code-oai-proxy/pkg/logger"
)

func runServe() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("configuration error", "err", err)
		os.Exit(1)
	}

	log := logger.New(cfg.DebugLog)

	// ── State ────────────────────────────────────────────────────────────────
	db, err := state.OpenDB(cfg.DataDir)
	if err != nil {
		log.Error("open state database", "err", err)
		os.Exit(1)
	}
	defer db.Close() //nolint:errcheck // best-effort cleanup

	mgr, err := state.New(db, filepath.Join(cfg.DataDir, "accounts"), log)
	if err != nil {
		log.Error("init state manager", "err", err)
		os.Exit(1) //nolint:gocritic // exitAfterDefer
	}
	log.Info("state loaded", "accounts", len(mgr.ListAccounts()))

	// ── Startup banner ────────────────────────────────────────────────────────
	logger.PrintBanner(version, cfg.Addr(), len(mgr.ListAccounts()), cfg.DefaultModel, cfg.RoundRobin)

	// ── Qwen client ───────────────────────────────────────────────────────────
	client := qwen.NewClient(cfg, mgr, log)

	// ── Background token rotator ──────────────────────────────────────────────
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	rotator := scheduler.NewTokenRotator(mgr, client.Auth(), log)
	go rotator.Start(ctx)

	resetter := scheduler.NewDailyResetter(mgr, log)
	go resetter.Start(ctx)

	flusher := state.NewFlusher(mgr, cfg.FlushInterval, log)
	go flusher.Start(ctx)

	// ── Routes ────────────────────────────────────────────────────────────────
	startTime := time.Now()
	mux := http.NewServeMux()

	// OpenAI-compatible API
	mux.HandleFunc("POST /v1/chat/completions", handlers.ChatCompletions(cfg, client))
	mux.HandleFunc("GET /v1/models", handlers.Models(client))
	mux.HandleFunc("POST /v1/web/search", handlers.WebSearch(client))

	// Anthropic Messages API compatibility
	mux.HandleFunc("POST /v1/messages", handlers.AnthropicMessages(cfg, client))

	// MCP (Model Context Protocol) — SSE transport + JSON-RPC 2.0 dispatch
	mcpHandler := mcp.New(cfg, client, log)
	mux.HandleFunc("GET /mcp", mcpHandler.ServeSSE)
	mux.HandleFunc("POST /mcp", mcpHandler.ServeJSONRPC)

	// Auth & health (public – no API-key check)
	mux.HandleFunc("POST /auth/initiate", handlers.AuthInitiate(client.Auth()))
	mux.HandleFunc("POST /auth/poll", handlers.AuthPoll(client.Auth(), mgr))
	mux.HandleFunc("GET /health", handlers.Health(mgr, startTime))

	// Catch-all
	mux.HandleFunc("/", handlers.NotFound())

	// ── Middleware chain ──────────────────────────────────────────────────────
	var handler http.Handler = mux
	handler = requireAuthSkipPublic(cfg, handler)
	handler = middleware.Recoverer(log)(handler)
	handler = middleware.RequestLogger(log)(handler)

	// ── HTTP server ───────────────────────────────────────────────────────────
	srv := &http.Server{
		Addr:         cfg.Addr(),
		Handler:      handler,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 6 * time.Minute,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		log.Info("listening", "addr", cfg.Addr())
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error("server error", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	log.Info("shutting down…")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("server shutdown", "err", err)
	}

	if err := mgr.Flush(shutdownCtx); err != nil {
		log.Error("flush state", "err", err)
	}
	log.Info("goodbye")
}

// requireAuthSkipPublic applies RequireAuth but bypasses /auth/* and /health.
func requireAuthSkipPublic(cfg *config.Config, next http.Handler) http.Handler {
	auth := middleware.RequireAuth(cfg)(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/auth/") ||
			r.URL.Path == "/health" ||
			r.URL.Path == "/mcp" {
			next.ServeHTTP(w, r)
			return
		}
		auth.ServeHTTP(w, r)
	})
}
