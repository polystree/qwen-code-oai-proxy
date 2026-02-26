// Package scheduler provides background goroutines for OAuth token maintenance.
package scheduler

import (
	"context"
	"log/slog"
	"time"

	"github.com/polystree/qwen-code-oai-proxy/internal/state"
)

const (
	refreshInterval   = 5 * time.Minute
	maxRefreshBuffer  = 30 * time.Minute // refresh any token expiring within 30 min
	interAccountDelay = 2 * time.Second  // delay between consecutive refreshes to avoid rate-limiting
)

// StateManager is the subset of state.Manager the scheduler needs.
type StateManager interface {
	ListAccounts() []*state.AccountCredentials
	GetAccount(id string) *state.AccountCredentials
	SetAccount(creds *state.AccountCredentials)
	AcquireAccountLock(accountID string)
	ReleaseAccountLock(accountID string)
	Flush(ctx context.Context) error
	ResetDailyFailures()
}

// AuthRefresher abstracts token refresh so it can be mocked in tests.
type AuthRefresher interface {
	RefreshAccessToken(ctx context.Context, creds *state.AccountCredentials) (*state.AccountCredentials, error)
}

// TokenRotator runs as a background goroutine and proactively refreshes
// Qwen OAuth tokens before they expire.
type TokenRotator struct {
	mgr  StateManager
	auth AuthRefresher
	log  *slog.Logger
}

// NewTokenRotator constructs a TokenRotator.
func NewTokenRotator(mgr StateManager, auth AuthRefresher, log *slog.Logger) *TokenRotator {
	return &TokenRotator{mgr: mgr, auth: auth, log: log}
}

// Start begins the refresh loop.  It blocks until ctx is cancelled.
// Typical usage: go rotator.Start(ctx).
func (r *TokenRotator) Start(ctx context.Context) {
	ticker := time.NewTicker(refreshInterval)
	defer ticker.Stop()

	r.log.Info("token rotator started", "interval", refreshInterval)
	for {
		select {
		case <-ctx.Done():
			r.log.Info("token rotator stopped")
			return
		case <-ticker.C:
			r.refreshExpiring(ctx)
		}
	}
}

func (r *TokenRotator) refreshExpiring(ctx context.Context) {
	accounts := r.mgr.ListAccounts()
	now := time.Now()

	refreshed := false
	for _, acc := range accounts {
		if !r.needsRefresh(acc, now) {
			continue
		}

		// Stagger refreshes to avoid hammering the OAuth endpoint.
		if refreshed {
			select {
			case <-ctx.Done():
				return
			case <-time.After(interAccountDelay):
			}
		}

		r.mgr.AcquireAccountLock(acc.ID)

		// Re-check after lock acquisition – another goroutine may have refreshed.
		current := r.mgr.GetAccount(acc.ID)
		if current != nil && !r.needsRefresh(current, now) {
			r.mgr.ReleaseAccountLock(acc.ID)
			continue
		}

		result, err := r.auth.RefreshAccessToken(ctx, acc)
		if err != nil {
			r.log.Warn("background token refresh failed", "account", acc.ID, "err", err)
			r.mgr.ReleaseAccountLock(acc.ID)
			refreshed = true
			continue
		}
		result.ID = acc.ID
		r.mgr.SetAccount(result)

		if err := r.mgr.Flush(ctx); err != nil {
			r.log.Warn("flush after token refresh failed", "account", acc.ID, "err", err)
		}

		r.mgr.ReleaseAccountLock(acc.ID)
		r.log.Info("background token refreshed", "account", acc.ID)
		refreshed = true
	}
}

// needsRefresh returns true if the token is missing, expired, or expiring soon.
// Accounts with a valid refresh token but no access token are eligible for refresh.
func (r *TokenRotator) needsRefresh(acc *state.AccountCredentials, now time.Time) bool {
	if acc.RefreshToken == "" {
		return false // can't refresh without a refresh token
	}
	if acc.AccessToken == "" || acc.ExpiryDate == 0 {
		return true // has refresh token but no access token – needs refresh
	}
	expiry := time.UnixMilli(acc.ExpiryDate)
	return expiry.Sub(now) < maxRefreshBuffer
}

// DailyResetter runs ResetDailyFailures once per day at midnight (local time),
// clearing any accounts that were marked failed on a previous calendar day.
type DailyResetter struct {
	mgr StateManager
	log *slog.Logger
}

// NewDailyResetter creates a new DailyResetter.
func NewDailyResetter(mgr StateManager, log *slog.Logger) *DailyResetter {
	return &DailyResetter{mgr: mgr, log: log}
}

// Start blocks until ctx is cancelled, firing ResetDailyFailures once per day
// at the next calendar midnight.
func (d *DailyResetter) Start(ctx context.Context) {
	for {
		next := nextMidnight()
		d.log.Info("daily failure reset scheduled", "fires_at", next.Format(time.RFC3339))

		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(next)):
		}

		d.mgr.ResetDailyFailures()
		d.log.Info("daily failure reset complete")
	}
}

// nextMidnight returns the next midnight in local time.
func nextMidnight() time.Time {
	now := time.Now()
	y, m, day := now.Date()
	return time.Date(y, m, day+1, 0, 0, 0, 0, now.Location())
}
