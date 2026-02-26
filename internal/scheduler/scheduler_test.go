package scheduler

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/polystree/qwen-code-oai-proxy/internal/state"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestNewTokenRotator(t *testing.T) {
	r := NewTokenRotator(nil, nil, discardLogger())
	if r == nil {
		t.Fatal("NewTokenRotator returned nil")
	}
}

// TestTokenRotatorStopsOnContext verifies that Start returns promptly when its
// context is cancelled, without blocking forever on the 5-minute ticker.
func TestTokenRotatorStopsOnContext(t *testing.T) {
	r := NewTokenRotator(nil, nil, discardLogger())

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel before Start is even called

	done := make(chan struct{})
	go func() {
		r.Start(ctx)
		close(done)
	}()

	select {
	case <-done:
		// Start returned cleanly — pass.
	case <-time.After(time.Second):
		t.Fatal("Start did not return within 1s after context cancellation")
	}
}

// --- mocks ---

// mockStateManager implements StateManager for testing.
type mockStateManager struct {
	mu            sync.Mutex
	accounts      map[string]*state.AccountCredentials
	flushCount    int
	acquiredLocks map[string]bool
}

func newMockStateManager() *mockStateManager {
	return &mockStateManager{
		accounts:      make(map[string]*state.AccountCredentials),
		acquiredLocks: make(map[string]bool),
	}
}

func (m *mockStateManager) ListAccounts() []*state.AccountCredentials {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*state.AccountCredentials, 0, len(m.accounts))
	for _, v := range m.accounts {
		cp := *v
		out = append(out, &cp)
	}
	return out
}

func (m *mockStateManager) GetAccount(id string) *state.AccountCredentials {
	m.mu.Lock()
	defer m.mu.Unlock()
	acc := m.accounts[id]
	if acc == nil {
		return nil
	}
	cp := *acc
	return &cp
}

func (m *mockStateManager) SetAccount(creds *state.AccountCredentials) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.accounts[creds.ID] = creds
}

func (m *mockStateManager) AcquireAccountLock(accountID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.acquiredLocks[accountID] = true
}

func (m *mockStateManager) ReleaseAccountLock(accountID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.acquiredLocks, accountID)
}

func (m *mockStateManager) Flush(_ context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.flushCount++
	return nil
}

func (m *mockStateManager) ResetDailyFailures() {
	m.mu.Lock()
	defer m.mu.Unlock()
}

func (m *mockStateManager) getFlushCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.flushCount
}

// mockAuthClient implements AuthRefresher for testing.
type mockAuthClient struct {
	refreshFn func(ctx context.Context, acc *state.AccountCredentials) (*state.AccountCredentials, error)
}

func (m *mockAuthClient) RefreshAccessToken(ctx context.Context, acc *state.AccountCredentials) (*state.AccountCredentials, error) {
	return m.refreshFn(ctx, acc)
}

// --- tests ---

// TestRefreshExpiring_FlushCalledAfterRefresh verifies that Flush() is called
// once per successfully-refreshed account.
func TestRefreshExpiring_FlushCalledAfterRefresh(t *testing.T) {
	mgr := newMockStateManager()

	// Account that needs refresh: expires within maxRefreshBuffer (30 min).
	mgr.SetAccount(&state.AccountCredentials{
		ID:           "acct-1",
		AccessToken:  "old-token",
		RefreshToken: "rt-1",
		ExpiryDate:   time.Now().Add(10 * time.Minute).UnixMilli(),
	})

	auth := &mockAuthClient{
		refreshFn: func(_ context.Context, acc *state.AccountCredentials) (*state.AccountCredentials, error) {
			return &state.AccountCredentials{
				AccessToken: "new-token",
				ExpiryDate:  time.Now().Add(1 * time.Hour).UnixMilli(),
			}, nil
		},
	}

	r := &TokenRotator{mgr: mgr, auth: auth, log: discardLogger()}
	r.refreshExpiring(context.Background())

	if got := mgr.getFlushCount(); got != 1 {
		t.Fatalf("expected Flush to be called 1 time, got %d", got)
	}

	// Verify the token was actually updated.
	updated := mgr.GetAccount("acct-1")
	if updated == nil {
		t.Fatal("account not found after refresh")
	}
	if updated.AccessToken != "new-token" {
		t.Errorf("access token not updated: got %q", updated.AccessToken)
	}
}

// TestRefreshExpiring_NoFlushOnRefreshFailure verifies that Flush is NOT called
// when the token refresh fails.
func TestRefreshExpiring_NoFlushOnRefreshFailure(t *testing.T) {
	mgr := newMockStateManager()
	mgr.SetAccount(&state.AccountCredentials{
		ID:           "acct-1",
		AccessToken:  "old-token",
		RefreshToken: "rt-1",
		ExpiryDate:   time.Now().Add(10 * time.Minute).UnixMilli(),
	})

	auth := &mockAuthClient{
		refreshFn: func(_ context.Context, _ *state.AccountCredentials) (*state.AccountCredentials, error) {
			return nil, context.DeadlineExceeded
		},
	}

	r := &TokenRotator{mgr: mgr, auth: auth, log: discardLogger()}
	r.refreshExpiring(context.Background())

	if got := mgr.getFlushCount(); got != 0 {
		t.Fatalf("expected Flush NOT to be called on refresh failure, got %d calls", got)
	}
}

// TestRefreshExpiring_SkipsAccountThatDoesNotNeedRefresh verifies that tokens
// with expiry far in the future are left untouched.
func TestRefreshExpiring_SkipsAccountThatDoesNotNeedRefresh(t *testing.T) {
	mgr := newMockStateManager()
	mgr.SetAccount(&state.AccountCredentials{
		ID:           "acct-1",
		AccessToken:  "fine-token",
		RefreshToken: "rt-1",
		ExpiryDate:   time.Now().Add(2 * time.Hour).UnixMilli(), // far from expiring
	})

	auth := &mockAuthClient{
		refreshFn: func(_ context.Context, _ *state.AccountCredentials) (*state.AccountCredentials, error) {
			t.Fatal("RefreshAccessToken should not have been called")
			return nil, nil
		},
	}

	r := &TokenRotator{mgr: mgr, auth: auth, log: discardLogger()}
	r.refreshExpiring(context.Background())

	if got := mgr.getFlushCount(); got != 0 {
		t.Fatalf("expected no Flush calls, got %d", got)
	}
}
