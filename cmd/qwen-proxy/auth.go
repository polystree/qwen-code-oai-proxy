package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"time"

	"github.com/polystree/qwen-code-oai-proxy/internal/config"
	"github.com/polystree/qwen-code-oai-proxy/internal/qwen"
	"github.com/polystree/qwen-code-oai-proxy/internal/state"
)

func runAuth() {
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))

	cfg, err := config.Load()
	if err != nil {
		log.Error("configuration error", "err", err)
		os.Exit(1) //nolint:gocritic // exitAfterDefer not applicable here
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	command := ""
	if len(os.Args) > 1 {
		command = os.Args[1]
	}

	switch command {
	case "list":
		authList(ctx, cfg, log)
	case "clear":
		authClear(ctx, cfg, log)
	case "remove":
		if len(os.Args) < 3 {
			fmt.Fprintln(os.Stderr, "usage: qwen-proxy auth remove <account-id>")
			os.Exit(1) //nolint:gocritic // exitAfterDefer acceptable for CLI commands
		}
		authRemove(ctx, cfg, log, os.Args[2])
	case "counts":
		authCounts(ctx, cfg, log)
	case "add":
		accountID := "default" //nolint:goconst // CLI default used contextually
		if len(os.Args) > 2 {
			accountID = os.Args[2]
		}
		authAdd(ctx, cfg, log, accountID)
	default:
		// Treat unknown arg as account ID for backward compat
		accountID := "default"
		if command != "" {
			accountID = command
		}
		authAdd(ctx, cfg, log, accountID)
	}
}

func authOpenManager(cfg *config.Config, log *slog.Logger) (mgr *state.Manager, cleanup func()) {
	db, err := state.OpenDB(cfg.DataDir)
	if err != nil {
		log.Error("open state database", "err", err)
		os.Exit(1) //nolint:gocritic // exitAfterDefer not applicable here
	}
	m, err := state.New(db, filepath.Join(cfg.DataDir, "accounts"), log)
	if err != nil {
		_ = db.Close()
		log.Error("init state manager", "err", err)
		os.Exit(1)
	}
	return m, func() { _ = db.Close() }
}

func authAdd(ctx context.Context, cfg *config.Config, log *slog.Logger, accountID string) {
	authClient := qwen.NewAuthClient(cfg)

	fmt.Println("Initiating device authentication flow…")
	flow, err := authClient.InitiateDeviceFlow(ctx)
	if err != nil {
		log.Error("device flow failed", "err", err)
		os.Exit(1) //nolint:gocritic // exitAfterDefer acceptable for CLI commands
	}

	fmt.Printf("\n=== Qwen Authentication ===\n")
	if flow.VerificationURIComplete != "" {
		fmt.Printf("1. Open:        %s\n", flow.VerificationURIComplete)
	} else {
		fmt.Printf("1. Open:        %s\n", flow.VerificationURI)
	}
	fmt.Printf("2. Enter code:  %s\n\n", flow.UserCode)
	fmt.Printf("Waiting for authorization (up to 5 minutes)…\n\n")

	creds, err := authClient.PollForToken(ctx, flow.DeviceCode, flow.CodeVerifier)
	if err != nil {
		log.Error("token poll failed", "err", err)
		os.Exit(1) //nolint:gocritic // exitAfterDefer acceptable for CLI commands
	}
	creds.ID = accountID

	mgr, cleanup := authOpenManager(cfg, log)
	defer cleanup()

	mgr.SetAccount(creds)
	if err := mgr.Flush(ctx); err != nil {
		log.Error("persist credentials", "err", err)
		os.Exit(1) //nolint:gocritic // exitAfterDefer acceptable for CLI commands
	}

	fmt.Printf("✓ Account '%s' authenticated and saved to %s/state.db and %s/accounts/\n", accountID, cfg.DataDir, cfg.DataDir)
}

func authList(_ context.Context, cfg *config.Config, log *slog.Logger) {
	mgr, cleanup := authOpenManager(cfg, log)
	defer cleanup()

	accounts := mgr.ListAccounts()
	if len(accounts) == 0 {
		fmt.Println("No accounts found.")
		return
	}

	sort.Slice(accounts, func(i, j int) bool { return accounts[i].ID < accounts[j].ID })

	fmt.Printf("\nFound %d account(s):\n\n", len(accounts))
	for _, acc := range accounts {
		valid := acc.IsTokenValid()
		status := "❌ Invalid/Expired"
		if valid {
			status = "✅ Valid"
		}

		fmt.Printf("  %s  %s\n", acc.ID, status)
		if acc.ExpiryDate > 0 {
			expiry := time.UnixMilli(acc.ExpiryDate)
			remaining := time.Until(expiry).Truncate(time.Second)
			if remaining > 0 {
				fmt.Printf("         expires: %s (%s remaining)\n", expiry.Format("2006-01-02 15:04:05"), remaining)
			} else {
				fmt.Printf("         expired: %s (%s ago)\n", expiry.Format("2006-01-02 15:04:05"), (-remaining).String())
			}
		}
	}
	fmt.Println()
}

func authClear(ctx context.Context, cfg *config.Config, log *slog.Logger) {
	mgr, cleanup := authOpenManager(cfg, log)
	defer cleanup()

	accounts := mgr.ListAccounts()
	if len(accounts) == 0 {
		fmt.Println("No accounts to clear.")
		return
	}

	for _, acc := range accounts {
		mgr.RemoveAccount(acc.ID)
	}

	if err := mgr.Flush(ctx); err != nil {
		log.Error("flush after clear failed", "err", err)
		os.Exit(1) //nolint:gocritic // exitAfterDefer acceptable for CLI commands
	}
	fmt.Printf("✓ Cleared %d account(s) from database\n", len(accounts))

	home, err := os.UserHomeDir()
	if err == nil {
		pattern := filepath.Join(home, ".qwen", "oauth_creds_*.json")
		files, _ := filepath.Glob(pattern)
		for _, f := range files {
			if err := os.Remove(f); err != nil {
				log.Warn("failed to remove creds file", "file", f, "err", err)
			}
		}
		if len(files) > 0 {
			fmt.Printf("✓ Removed %d creds file(s) from ~/.qwen/\n", len(files))
		}

		defaultCreds := filepath.Join(home, ".qwen", "oauth_creds.json")
		if err := os.Remove(defaultCreds); err == nil {
			fmt.Println("✓ Removed default ~/.qwen/oauth_creds.json")
		}
	}
}

func authRemove(ctx context.Context, cfg *config.Config, log *slog.Logger, accountID string) {
	mgr, cleanup := authOpenManager(cfg, log)
	defer cleanup()

	acc := mgr.GetAccount(accountID)
	if acc == nil {
		fmt.Printf("Account '%s' not found.\n", accountID)
		os.Exit(1) //nolint:gocritic // exitAfterDefer acceptable for CLI commands
	}

	mgr.RemoveAccount(accountID)
	if err := mgr.Flush(ctx); err != nil {
		log.Error("flush after remove failed", "err", err)
		os.Exit(1) //nolint:gocritic // exitAfterDefer acceptable for CLI commands
	}

	fmt.Printf("✓ Account '%s' removed from database\n", accountID)

	home, err := os.UserHomeDir()
	if err == nil {
		credsFile := filepath.Join(home, ".qwen", fmt.Sprintf("oauth_creds_%s.json", accountID))
		if err := os.Remove(credsFile); err == nil {
			fmt.Printf("✓ Removed ~/.qwen/oauth_creds_%s.json\n", accountID)
		}
	}
}

func authCounts(_ context.Context, cfg *config.Config, log *slog.Logger) {
	mgr, cleanup := authOpenManager(cfg, log)
	defer cleanup()

	accounts := mgr.ListAccounts()
	if len(accounts) == 0 {
		fmt.Println("No accounts found.")
		return
	}

	sort.Slice(accounts, func(i, j int) bool { return accounts[i].ID < accounts[j].ID })

	fmt.Printf("\nRequest counts for %d account(s):\n\n", len(accounts))
	for _, acc := range accounts {
		count := mgr.GetRequestCount(acc.ID)
		valid := acc.IsTokenValid()
		status := "❌"
		if valid {
			status = "✅"
		}
		fmt.Printf("  %s  %-10s  requests: %d\n", status, acc.ID, count)
	}
	fmt.Println()
}
