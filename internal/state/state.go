package state

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// AccountCredentials holds OAuth credentials for a single Qwen account.
type AccountCredentials struct {
	ID           string `json:"id"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ResourceURL  string `json:"resource_url"`
	ExpiryDate   int64  `json:"expiry_date"` // Unix milliseconds
}

// IsTokenValid reports whether the token is present and not yet expired
// (leaving a safety buffer of 30 s).
func (a *AccountCredentials) IsTokenValid() bool {
	if a.AccessToken == "" || a.ExpiryDate == 0 {
		return false
	}
	expiry := time.UnixMilli(a.ExpiryDate)
	return time.Now().Add(30 * time.Second).Before(expiry)
}

// TokenUsageEntry tracks cumulative token consumption for one account/day.
type TokenUsageEntry struct {
	InputTokens  int64
	OutputTokens int64
}

// Manager holds in-memory caches backed by SQLite and JSON file backups.
// All map mutations are protected by sync.RWMutex instances so multiple
// goroutines can safely call the public methods concurrently.
type Manager struct {
	db      *sql.DB
	log     *slog.Logger
	jsonDir string // directory for per-account JSON backup files

	// General state lock (request counts, token usage, failed accounts)
	mu             sync.RWMutex
	requestCounts  map[string]map[string]int64            // account_id → date → count
	tokenUsage     map[string]map[string]*TokenUsageEntry // account_id → date → usage
	failedAccounts map[string]string                      // account_id → failed_date (ISO 8601)

	// Account credentials
	accountMu sync.RWMutex
	accounts  map[string]*AccountCredentials

	// Per-account refresh locks (prevent concurrent token refreshes for the same account)
	locksMu      sync.Mutex
	accountLocks map[string]*sync.Mutex
}

// New creates a Manager, opens the DB, and loads persisted state into memory.
// jsonDir is the directory where per-account JSON backup files are stored.
// Pass an empty string to disable JSON persistence.
func New(db *sql.DB, jsonDir string, log *slog.Logger) (*Manager, error) {
	m := &Manager{
		db:             db,
		log:            log,
		jsonDir:        jsonDir,
		requestCounts:  make(map[string]map[string]int64),
		tokenUsage:     make(map[string]map[string]*TokenUsageEntry),
		failedAccounts: make(map[string]string),
		accounts:       make(map[string]*AccountCredentials),
		accountLocks:   make(map[string]*sync.Mutex),
	}
	if err := m.loadFromDB(); err != nil {
		return nil, fmt.Errorf("load state from db: %w", err)
	}
	// Recover any accounts present in JSON files but missing from the DB
	// (e.g. after accidental DB deletion or corruption).
	if err := m.mergeFromJSON(); err != nil {
		m.log.Warn("could not merge JSON account backups", "err", err)
	}
	return m, nil
}

// ─── Request counts ──────────────────────────────────────────────────────────

// IncrementRequestCount increments today's request counter for accountID.
func (m *Manager) IncrementRequestCount(accountID string) {
	today := todayStr()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.requestCounts[accountID] == nil {
		m.requestCounts[accountID] = make(map[string]int64)
	}
	m.requestCounts[accountID][today]++
}

// GetRequestCount returns today's request count for accountID.
func (m *Manager) GetRequestCount(accountID string) int64 {
	today := todayStr()
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.requestCounts[accountID] == nil {
		return 0
	}
	return m.requestCounts[accountID][today]
}

// ─── Token usage ──────────────────────────────────────────────────────────────

// AddTokenUsage accumulates input/output tokens for accountID today.
func (m *Manager) AddTokenUsage(accountID string, inputTokens, outputTokens int64) {
	today := todayStr()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tokenUsage[accountID] == nil {
		m.tokenUsage[accountID] = make(map[string]*TokenUsageEntry)
	}
	e := m.tokenUsage[accountID][today]
	if e == nil {
		e = &TokenUsageEntry{}
		m.tokenUsage[accountID][today] = e
	}
	e.InputTokens += inputTokens
	e.OutputTokens += outputTokens
}

// GetTokenUsage returns today's cumulative token usage for accountID.
func (m *Manager) GetTokenUsage(accountID string) (inputTokens, outputTokens int64) {
	today := todayStr()
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.tokenUsage[accountID] == nil {
		return 0, 0
	}
	e := m.tokenUsage[accountID][today]
	if e == nil {
		return 0, 0
	}
	return e.InputTokens, e.OutputTokens
}

// ─── Failed accounts ──────────────────────────────────────────────────────────

// IsAccountFailed reports whether accountID is currently marked as failed.
func (m *Manager) IsAccountFailed(accountID string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.failedAccounts[accountID]
	return ok
}

// MarkAccountFailed marks accountID as failed (resets automatically the next day).
func (m *Manager) MarkAccountFailed(accountID string) {
	today := todayStr()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failedAccounts[accountID] = today
}

// UnmarkAccountFailed clears the failed mark for accountID.
func (m *Manager) UnmarkAccountFailed(accountID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.failedAccounts, accountID)
}

// ResetDailyFailures removes all failed-account entries that were set before today.
func (m *Manager) ResetDailyFailures() {
	today := todayStr()
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, date := range m.failedAccounts {
		if date != today {
			delete(m.failedAccounts, id)
		}
	}
}

// ─── Account credentials ──────────────────────────────────────────────────────

// SetAccount upserts the credentials for an account and writes a JSON backup.
func (m *Manager) SetAccount(creds *AccountCredentials) {
	m.accountMu.Lock()
	m.accounts[creds.ID] = creds
	m.accountMu.Unlock()
	if err := writeAccountJSON(m.jsonDir, creds); err != nil {
		m.log.Warn("could not write account JSON backup", "account", creds.ID, "err", err)
	}
}

// GetAccount returns a deep copy of the credentials for id, or nil if not found.
func (m *Manager) GetAccount(id string) *AccountCredentials {
	m.accountMu.RLock()
	defer m.accountMu.RUnlock()
	acc := m.accounts[id]
	if acc == nil {
		return nil
	}
	cp := *acc
	return &cp
}

// ListAccounts returns a deep-copied snapshot of all stored accounts.
// Callers may freely mutate the returned values without affecting internal state.
func (m *Manager) ListAccounts() []*AccountCredentials {
	m.accountMu.RLock()
	defer m.accountMu.RUnlock()
	out := make([]*AccountCredentials, 0, len(m.accounts))
	for _, v := range m.accounts {
		cp := *v
		out = append(out, &cp)
	}
	return out
}

// RemoveAccount deletes the account with the given id and its JSON backup.
func (m *Manager) RemoveAccount(id string) {
	m.accountMu.Lock()
	delete(m.accounts, id)
	m.accountMu.Unlock()
	if err := removeAccountJSON(m.jsonDir, id); err != nil {
		m.log.Warn("could not remove account JSON backup", "account", id, "err", err)
	}
}

// ─── Per-account refresh locks ────────────────────────────────────────────────

// AcquireAccountLock serialises token-refresh operations for a single account.
func (m *Manager) AcquireAccountLock(accountID string) {
	m.locksMu.Lock()
	if m.accountLocks[accountID] == nil {
		m.accountLocks[accountID] = &sync.Mutex{}
	}
	mu := m.accountLocks[accountID]
	m.locksMu.Unlock()
	mu.Lock()
}

// ReleaseAccountLock releases the per-account refresh lock.
func (m *Manager) ReleaseAccountLock(accountID string) {
	m.locksMu.Lock()
	mu := m.accountLocks[accountID]
	m.locksMu.Unlock()
	if mu != nil {
		mu.Unlock()
	}
}

// ─── Persistence ──────────────────────────────────────────────────────────────

// Flush writes the in-memory state to SQLite atomically.
func (m *Manager) Flush(ctx context.Context) error {
	// Snapshot under read lock to minimise lock hold time.
	m.mu.RLock()
	rc := cloneRequestCounts(m.requestCounts)
	tu := cloneTokenUsage(m.tokenUsage)
	fa := cloneStringMap(m.failedAccounts)
	m.mu.RUnlock()

	m.accountMu.RLock()
	accs := make([]*AccountCredentials, 0, len(m.accounts))
	for _, v := range m.accounts {
		cp := *v
		accs = append(accs, &cp)
	}
	m.accountMu.RUnlock()

	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // rollback after commit is a no-op

	if err := flushRequestCounts(ctx, tx, rc); err != nil {
		return err
	}
	if err := flushTokenUsage(ctx, tx, tu); err != nil {
		return err
	}
	if err := flushFailedAccounts(ctx, tx, fa); err != nil {
		return err
	}
	if err := flushAccounts(ctx, tx, accs); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}

	// Write JSON backups after a successful DB flush.
	for _, acc := range accs {
		if err := writeAccountJSON(m.jsonDir, acc); err != nil {
			m.log.Warn("could not write account JSON backup", "account", acc.ID, "err", err)
		}
	}
	return nil
}

// flushRequestCounts persists the request counts to the database.
func flushRequestCounts(ctx context.Context, tx *sql.Tx, rc map[string]map[string]int64) error {
	for accountID, dates := range rc {
		for date, count := range dates {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO request_counts (account_id, date, count) VALUES (?, ?, ?)
				ON CONFLICT(account_id, date) DO UPDATE SET count = excluded.count`,
				accountID, date, count); err != nil {
				return fmt.Errorf("upsert request_counts(%s/%s): %w", accountID, date, err)
			}
		}
	}
	return nil
}

// flushTokenUsage persists the token usage to the database.
func flushTokenUsage(ctx context.Context, tx *sql.Tx, tu map[string]map[string]*TokenUsageEntry) error {
	for accountID, dates := range tu {
		for date, e := range dates {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO token_usage (account_id, date, input_tokens, output_tokens) VALUES (?, ?, ?, ?)
				ON CONFLICT(account_id, date) DO UPDATE SET
					input_tokens  = excluded.input_tokens,
					output_tokens = excluded.output_tokens`,
				accountID, date, e.InputTokens, e.OutputTokens); err != nil {
				return fmt.Errorf("upsert token_usage(%s/%s): %w", accountID, date, err)
			}
		}
	}
	return nil
}

// flushFailedAccounts persists the failed accounts to the database.
func flushFailedAccounts(ctx context.Context, tx *sql.Tx, fa map[string]string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM failed_accounts`); err != nil {
		return fmt.Errorf("clear failed_accounts: %w", err)
	}
	for accountID, date := range fa {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO failed_accounts (account_id, failed_date) VALUES (?, ?)`,
			accountID, date); err != nil {
			return fmt.Errorf("insert failed_account(%s): %w", accountID, err)
		}
	}
	return nil
}

// flushAccounts persists the accounts to the database.
func flushAccounts(ctx context.Context, tx *sql.Tx, accs []*AccountCredentials) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM accounts`); err != nil {
		return fmt.Errorf("clear accounts: %w", err)
	}
	for _, acc := range accs {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO accounts (id, access_token, refresh_token, token_type, resource_url, expiry_date)
			VALUES (?, ?, ?, ?, ?, ?)`,
			acc.ID, acc.AccessToken, acc.RefreshToken, acc.TokenType, acc.ResourceURL, acc.ExpiryDate); err != nil {
			return fmt.Errorf("insert account(%s): %w", acc.ID, err)
		}
	}
	return nil
}

func (m *Manager) loadFromDB() error {
	rows, err := m.db.Query(
		`SELECT id, access_token, refresh_token, token_type, resource_url, expiry_date FROM accounts`)
	if err != nil {
		return fmt.Errorf("query accounts: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup
	for rows.Next() {
		acc := &AccountCredentials{}
		if err := rows.Scan(&acc.ID, &acc.AccessToken, &acc.RefreshToken,
			&acc.TokenType, &acc.ResourceURL, &acc.ExpiryDate); err != nil {
			return fmt.Errorf("scan account: %w", err)
		}
		m.accounts[acc.ID] = acc
	}
	if err := rows.Err(); err != nil {
		return err
	}

	rows2, err := m.db.Query(`SELECT account_id, date, count FROM request_counts`)
	if err != nil {
		return fmt.Errorf("query request_counts: %w", err)
	}
	defer rows2.Close() //nolint:errcheck // best-effort cleanup
	for rows2.Next() {
		var accountID, date string
		var count int64
		if err := rows2.Scan(&accountID, &date, &count); err != nil {
			return fmt.Errorf("scan request_count: %w", err)
		}
		if m.requestCounts[accountID] == nil {
			m.requestCounts[accountID] = make(map[string]int64)
		}
		m.requestCounts[accountID][date] = count
	}
	if err := rows2.Err(); err != nil {
		return err
	}

	rows3, err := m.db.Query(`SELECT account_id, date, input_tokens, output_tokens FROM token_usage`)
	if err != nil {
		return fmt.Errorf("query token_usage: %w", err)
	}
	defer rows3.Close() //nolint:errcheck // best-effort cleanup
	for rows3.Next() {
		var accountID, date string
		var in, out int64
		if err := rows3.Scan(&accountID, &date, &in, &out); err != nil {
			return fmt.Errorf("scan token_usage: %w", err)
		}
		if m.tokenUsage[accountID] == nil {
			m.tokenUsage[accountID] = make(map[string]*TokenUsageEntry)
		}
		m.tokenUsage[accountID][date] = &TokenUsageEntry{InputTokens: in, OutputTokens: out}
	}
	if err := rows3.Err(); err != nil {
		return err
	}

	rows4, err := m.db.Query(`SELECT account_id, failed_date FROM failed_accounts`)
	if err != nil {
		return fmt.Errorf("query failed_accounts: %w", err)
	}
	defer rows4.Close() //nolint:errcheck // best-effort cleanup
	for rows4.Next() {
		var accountID, failedDate string
		if err := rows4.Scan(&accountID, &failedDate); err != nil {
			return fmt.Errorf("scan failed_account: %w", err)
		}
		m.failedAccounts[accountID] = failedDate
	}
	return rows4.Err()
}

// ─── Helpers ─────────────────────────────────────────────────────────────────

// mergeFromJSON loads JSON backup files and adds any accounts not already
// present in memory (e.g. after DB loss or corruption).
func (m *Manager) mergeFromJSON() error {
	jsonAccounts, err := loadAccountsFromDir(m.jsonDir)
	if err != nil {
		return err
	}
	m.accountMu.Lock()
	defer m.accountMu.Unlock()
	recovered := 0
	for _, acc := range jsonAccounts {
		existing, exists := m.accounts[acc.ID]
		if !exists || acc.ExpiryDate > existing.ExpiryDate {
			// Prefer JSON when the account is absent or JSON has a fresher token
			// (e.g. refreshed in-process but the DB was never flushed).
			m.accounts[acc.ID] = acc
			recovered++
		}
	}
	if recovered > 0 {
		m.log.Info("recovered accounts from JSON backups", "count", recovered)
	}
	return nil
}

func todayStr() string { return time.Now().UTC().Format("2006-01-02") }

func cloneRequestCounts(src map[string]map[string]int64) map[string]map[string]int64 {
	dst := make(map[string]map[string]int64, len(src))
	for k, v := range src {
		inner := make(map[string]int64, len(v))
		for k2, v2 := range v {
			inner[k2] = v2
		}
		dst[k] = inner
	}
	return dst
}

func cloneTokenUsage(src map[string]map[string]*TokenUsageEntry) map[string]map[string]*TokenUsageEntry {
	dst := make(map[string]map[string]*TokenUsageEntry, len(src))
	for k, v := range src {
		inner := make(map[string]*TokenUsageEntry, len(v))
		for k2, v2 := range v {
			inner[k2] = &TokenUsageEntry{InputTokens: v2.InputTokens, OutputTokens: v2.OutputTokens}
		}
		dst[k] = inner
	}
	return dst
}

func cloneStringMap(src map[string]string) map[string]string {
	dst := make(map[string]string, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}
