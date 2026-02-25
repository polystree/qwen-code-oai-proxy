// Package state provides persistent storage (SQLite) and in-memory caches for
// account credentials, request counts, token usage, and failed-account tracking.
package state

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite" // CGO-free SQLite driver
)

// schema defines the initial table set.  All tables use CREATE IF NOT EXISTS so
// the same migration function can run safely on every startup.
const schema = `
CREATE TABLE IF NOT EXISTS accounts (
	id            TEXT PRIMARY KEY,
	access_token  TEXT NOT NULL DEFAULT '',
	refresh_token TEXT NOT NULL DEFAULT '',
	token_type    TEXT NOT NULL DEFAULT 'Bearer',
	resource_url  TEXT NOT NULL DEFAULT '',
	expiry_date   INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS request_counts (
	account_id TEXT NOT NULL,
	date       TEXT NOT NULL,   -- ISO 8601 date, e.g. "2026-01-15"
	count      INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (account_id, date)
);

CREATE TABLE IF NOT EXISTS token_usage (
	account_id    TEXT NOT NULL,
	date          TEXT NOT NULL,
	input_tokens  INTEGER NOT NULL DEFAULT 0,
	output_tokens INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (account_id, date)
);

CREATE TABLE IF NOT EXISTS failed_accounts (
	account_id  TEXT PRIMARY KEY,
	failed_date TEXT NOT NULL
);

PRAGMA journal_mode=WAL;
PRAGMA synchronous=NORMAL;
`

// OpenDB opens (or creates) the SQLite database at <dataDir>/state.db and
// runs all schema migrations.
func OpenDB(dataDir string) (*sql.DB, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create data dir %q: %w", dataDir, err)
	}

	dbPath := filepath.Join(dataDir, "state.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite at %q: %w", dbPath, err)
	}

	// SQLite only supports one writer at a time; a pool of one avoids SQLITE_BUSY.
	db.SetMaxOpenConns(1)

	if err := migrate(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("run migrations: %w", err)
	}

	return db, nil
}

func migrate(db *sql.DB) error {
	if _, err := db.Exec(schema); err != nil {
		return err
	}
	return nil
}
