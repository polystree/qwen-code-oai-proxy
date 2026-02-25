package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/polystree/qwen-code-oai-proxy/internal/state"
)

// legacyCreds mirrors the JSON structure written by the Node.js proxy.
type legacyCreds struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ResourceURL  string `json:"resource_url"`
	ExpiryDate   int64  `json:"expiry_date"`
}

func runMigrate() {
	home, _ := os.UserHomeDir()
	defaultSource := filepath.Join(home, ".qwen")
	defaultDataDir := os.Getenv("DATA_DIR")
	if defaultDataDir == "" {
		defaultDataDir = "data"
	}

	sourceDir := flag.String("source", defaultSource, "directory containing oauth_creds*.json files")
	dataDir := flag.String("data-dir", defaultDataDir, "proxy data directory (contains state.db)")
	skipExisting := flag.Bool("skip-existing", false, "skip accounts already present in the database")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))

	// ── Open target SQLite DB ──────────────────────────────────────────────────
	db, err := state.OpenDB(*dataDir)
	if err != nil {
		log.Error("failed to open database", "dataDir", *dataDir, "err", err)
		os.Exit(1)
	}
	defer db.Close() //nolint:errcheck // best-effort cleanup

	mgr, err := state.New(db, filepath.Join(*dataDir, "accounts"), log)
	if err != nil {
		log.Error("failed to init state manager", "err", err)
		os.Exit(1) //nolint:gocritic // exitAfterDefer
	}

	// ── Discover legacy credential files ──────────────────────────────────────
	pattern := filepath.Join(*sourceDir, "oauth_creds*.json")
	files, err := filepath.Glob(pattern)
	if err != nil || len(files) == 0 {
		log.Error("no credential files found", "pattern", pattern)
		os.Exit(1)
	}

	fmt.Printf("Found %d credential file(s) in %s\n\n", len(files), *sourceDir)

	var imported, skipped, failed int

	for _, path := range files {
		id := migrateAccountID(path)

		if *skipExisting && mgr.GetAccount(id) != nil {
			fmt.Printf("  SKIP  %-12s (already exists)\n", id)
			skipped++
			continue
		}

		creds, err := readLegacyFile(path)
		if err != nil {
			fmt.Printf("  FAIL  %-12s %v\n", id, err)
			failed++
			continue
		}

		if creds.AccessToken == "" {
			fmt.Printf("  FAIL  %-12s missing access_token\n", id)
			failed++
			continue
		}

		mgr.SetAccount(&state.AccountCredentials{
			ID:           id,
			AccessToken:  creds.AccessToken,
			RefreshToken: creds.RefreshToken,
			TokenType:    creds.TokenType,
			ResourceURL:  creds.ResourceURL,
			ExpiryDate:   creds.ExpiryDate,
		})

		fmt.Printf("  OK    %-12s expiry=%d\n", id, creds.ExpiryDate)
		imported++
	}

	// ── Persist ────────────────────────────────────────────────────────────────
	if imported > 0 {
		if err := mgr.Flush(context.Background()); err != nil {
			log.Error("failed to flush state to database", "err", err)
			os.Exit(1)
		}
	}

	fmt.Printf("\nDone — imported: %d  skipped: %d  failed: %d\n", imported, skipped, failed)
	if failed > 0 {
		os.Exit(1)
	}
}

// migrateAccountID derives an account ID from the credential filename.
//
//	oauth_creds_a0.json → "a0"
//	oauth_creds.json    → "default"
func migrateAccountID(path string) string {
	base := filepath.Base(path)
	name := strings.TrimSuffix(base, ".json")
	name = strings.TrimPrefix(name, "oauth_creds")
	name = strings.TrimPrefix(name, "_")
	if name == "" {
		return "default"
	}
	return name
}

func readLegacyFile(path string) (*legacyCreds, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var creds legacyCreds
	if err := json.Unmarshal(data, &creds); err != nil {
		return nil, fmt.Errorf("JSON parse error: %w", err)
	}
	return &creds, nil
}
