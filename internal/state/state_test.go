package state_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/polystree/qwen-code-oai-proxy/internal/state"
)

func TestListAccountsReturnsDeepCopies(t *testing.T) {
	mgr, _ := newTestManager(t)

	mgr.SetAccount(&state.AccountCredentials{
		ID:          "acct-1",
		AccessToken: "original-token",
		ExpiryDate:  9999999999999,
	})

	// Get a snapshot via ListAccounts.
	accounts := mgr.ListAccounts()
	if len(accounts) != 1 {
		t.Fatalf("expected 1 account, got %d", len(accounts))
	}

	// Mutate the returned copy.
	accounts[0].AccessToken = "mutated-token"

	// Verify internal state is unaffected.
	fresh := mgr.GetAccount("acct-1")
	if fresh == nil {
		t.Fatal("expected account acct-1 to exist")
	}
	if fresh.AccessToken != "original-token" {
		t.Errorf("internal state was mutated: got AccessToken=%q, want %q",
			fresh.AccessToken, "original-token")
	}
}

func TestGetAccountReturnsDeepCopy(t *testing.T) {
	mgr, _ := newTestManager(t)

	mgr.SetAccount(&state.AccountCredentials{
		ID:          "acct-2",
		AccessToken: "original",
	})

	acc := mgr.GetAccount("acct-2")
	if acc == nil {
		t.Fatal("expected account acct-2 to exist")
	}
	acc.AccessToken = "mutated"

	fresh := mgr.GetAccount("acct-2")
	if fresh.AccessToken != "original" {
		t.Errorf("internal state was mutated via GetAccount: got %q, want %q",
			fresh.AccessToken, "original")
	}
}

func TestGetAccountReturnsNilForMissing(t *testing.T) {
	mgr, _ := newTestManager(t)

	if acc := mgr.GetAccount("nonexistent"); acc != nil {
		t.Errorf("expected nil for missing account, got %+v", acc)
	}
}

func TestListAccountsConcurrentAccess(t *testing.T) {
	mgr, _ := newTestManager(t)

	for i := 0; i < 5; i++ {
		mgr.SetAccount(&state.AccountCredentials{
			ID:          "acct-" + string(rune('a'+i)),
			AccessToken: "token-" + string(rune('a'+i)),
		})
	}

	// Hammer ListAccounts and SetAccount concurrently to detect races under -race.
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			accounts := mgr.ListAccounts()
			// Mutate copies — must not race with internal state.
			for _, a := range accounts {
				a.AccessToken = "overwritten"
			}
		}()
		go func() {
			defer wg.Done()
			mgr.SetAccount(&state.AccountCredentials{
				ID:          "acct-a",
				AccessToken: "refreshed",
			})
		}()
	}
	wg.Wait()
}

func TestConcurrentRequestCounting(t *testing.T) {
	mgr, _ := newTestManager(t)

	const goroutines = 100
	const incrementsPerGoroutine = 100
	expected := int64(goroutines * incrementsPerGoroutine)

	var wg sync.WaitGroup
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < incrementsPerGoroutine; j++ {
				mgr.IncrementRequestCount("test-account")
			}
		}()
	}
	wg.Wait()

	count := mgr.GetRequestCount("test-account")
	if count != expected {
		t.Errorf("expected request count %d, got %d", expected, count)
	}
}

func TestConcurrentRequestCountingMultipleAccounts(t *testing.T) {
	mgr, _ := newTestManager(t)

	accounts := []string{"acc-a", "acc-b", "acc-c"}
	const goroutinesPerAccount = 50
	const incrementsPerGoroutine = 50
	expected := int64(goroutinesPerAccount * incrementsPerGoroutine)

	var wg sync.WaitGroup
	for _, accountID := range accounts {
		for i := 0; i < goroutinesPerAccount; i++ {
			wg.Add(1)
			accID := accountID
			go func() {
				defer wg.Done()
				for j := 0; j < incrementsPerGoroutine; j++ {
					mgr.IncrementRequestCount(accID)
				}
			}()
		}
	}
	wg.Wait()

	for _, accountID := range accounts {
		count := mgr.GetRequestCount(accountID)
		if count != expected {
			t.Errorf("account %s: expected count %d, got %d", accountID, expected, count)
		}
	}
}

func TestConcurrentTokenUsage(t *testing.T) {
	mgr, _ := newTestManager(t)

	const goroutines = 100
	const inputPerCall = int64(10)
	const outputPerCall = int64(20)
	expectedInput := inputPerCall * goroutines
	expectedOutput := outputPerCall * goroutines

	var wg sync.WaitGroup
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			mgr.AddTokenUsage("acc1", inputPerCall, outputPerCall)
		}()
	}
	wg.Wait()

	input, output := mgr.GetTokenUsage("acc1")
	if input != expectedInput {
		t.Errorf("expected input tokens %d, got %d", expectedInput, input)
	}
	if output != expectedOutput {
		t.Errorf("expected output tokens %d, got %d", expectedOutput, output)
	}
}

func TestConcurrentAccountReadWrite(t *testing.T) {
	mgr, _ := newTestManager(t)

	const N = 50

	// Writers add unique accounts
	var wg sync.WaitGroup
	for i := 0; i < N; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			mgr.SetAccount(&state.AccountCredentials{
				ID:          fmt.Sprintf("writer-%d", idx),
				AccessToken: fmt.Sprintf("token-%d", idx),
			})
		}(i)
	}

	// Readers read concurrently
	for i := 0; i < N; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = mgr.ListAccounts()
			for j := 0; j < N; j++ {
				_ = mgr.GetAccount(fmt.Sprintf("writer-%d", j))
			}
		}()
	}

	wg.Wait()
	// If we get here without data races (detected by -race), the test passes.
}

func TestListAccountsReturnsIsolatedCopies(t *testing.T) {
	mgr, _ := newTestManager(t)

	mgr.SetAccount(&state.AccountCredentials{
		ID:          "isolated-test",
		AccessToken: "original-token",
	})

	// Get first copy and mutate it
	accounts := mgr.ListAccounts()
	if len(accounts) != 1 {
		t.Fatalf("expected 1 account, got %d", len(accounts))
	}
	accounts[0].AccessToken = "mutated-in-list"

	// Get account directly - should still have original
	acc := mgr.GetAccount("isolated-test")
	if acc.AccessToken != "original-token" {
		t.Errorf("GetAccount returned mutated token: got %q, want %q", acc.AccessToken, "original-token")
	}

	// Get another ListAccounts call - should also have original
	accounts2 := mgr.ListAccounts()
	if accounts2[0].AccessToken != "original-token" {
		t.Errorf("second ListAccounts returned mutated token: got %q, want %q", accounts2[0].AccessToken, "original-token")
	}
}

func TestConcurrentFailedAccountMarking(t *testing.T) {
	mgr, _ := newTestManager(t)

	accountID := "fail-test-account"
	const goroutines = 50

	var wg sync.WaitGroup

	// Writers: Mark and Unmark
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			mgr.MarkAccountFailed(accountID)
		}()
	}

	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			mgr.UnmarkAccountFailed(accountID)
		}()
	}

	// Readers: check status
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = mgr.IsAccountFailed(accountID)
		}()
	}

	wg.Wait()

	// After all operations, account should be unmarked (last operation wins)
	// This test mainly verifies no races occur during concurrent operations
}

func TestFlushPersistsState(t *testing.T) {
	mgr, db := newTestManager(t)

	// Set up accounts
	mgr.SetAccount(&state.AccountCredentials{
		ID:           "flush-test-1",
		AccessToken:  "token-1",
		RefreshToken: "refresh-1",
		TokenType:    "Bearer",
		ResourceURL:  "https://example.com",
		ExpiryDate:   9999999999999,
	})
	mgr.SetAccount(&state.AccountCredentials{
		ID:           "flush-test-2",
		AccessToken:  "token-2",
		RefreshToken: "refresh-2",
	})

	// Set up request counts
	mgr.IncrementRequestCount("flush-test-1")
	mgr.IncrementRequestCount("flush-test-1")
	mgr.IncrementRequestCount("flush-test-2")

	// Set up token usage
	mgr.AddTokenUsage("flush-test-1", 100, 200)
	mgr.AddTokenUsage("flush-test-2", 300, 400)

	// Set up failed accounts
	mgr.MarkAccountFailed("flush-test-1")

	// Flush to DB
	err := mgr.Flush(context.Background())
	if err != nil {
		t.Fatalf("Flush failed: %v", err)
	}

	// Create a new manager from the same DB
	mgr2, err := state.New(db, "", newTestLogger())
	if err != nil {
		t.Fatalf("state.New failed: %v", err)
	}

	// Verify accounts
	acc1 := mgr2.GetAccount("flush-test-1")
	if acc1 == nil {
		t.Fatal("expected flush-test-1 account to exist")
	}
	if acc1.AccessToken != "token-1" || acc1.RefreshToken != "refresh-1" {
		t.Errorf("account 1 mismatch: got %+v", acc1)
	}

	acc2 := mgr2.GetAccount("flush-test-2")
	if acc2 == nil {
		t.Fatal("expected flush-test-2 account to exist")
	}
	if acc2.AccessToken != "token-2" {
		t.Errorf("account 2 mismatch: got %+v", acc2)
	}

	// Verify request counts
	if mgr2.GetRequestCount("flush-test-1") != 2 {
		t.Errorf("flush-test-1 request count: got %d, want 2", mgr2.GetRequestCount("flush-test-1"))
	}
	if mgr2.GetRequestCount("flush-test-2") != 1 {
		t.Errorf("flush-test-2 request count: got %d, want 1", mgr2.GetRequestCount("flush-test-2"))
	}

	// Verify token usage
	in, out := mgr2.GetTokenUsage("flush-test-1")
	if in != 100 || out != 200 {
		t.Errorf("flush-test-1 token usage: got (%d, %d), want (100, 200)", in, out)
	}
	in, out = mgr2.GetTokenUsage("flush-test-2")
	if in != 300 || out != 400 {
		t.Errorf("flush-test-2 token usage: got (%d, %d), want (300, 400)", in, out)
	}

	// Verify failed accounts
	if !mgr2.IsAccountFailed("flush-test-1") {
		t.Error("flush-test-1 should be marked as failed")
	}
	if mgr2.IsAccountFailed("flush-test-2") {
		t.Error("flush-test-2 should not be marked as failed")
	}
}

func TestManagerInitFromDB(t *testing.T) {
	// Pre-populate SQLite with known data
	db, err := state.OpenDB(t.TempDir())
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	today := time.Now().UTC().Format("2006-01-02")
	yesterday := time.Now().UTC().AddDate(0, 0, -1).Format("2006-01-02")

	// Insert accounts directly
	_, err = db.Exec(`
		INSERT INTO accounts (id, access_token, refresh_token, token_type, resource_url, expiry_date)
		VALUES (?, ?, ?, ?, ?, ?)`,
		"pre-pop-1", "access-token-1", "refresh-token-1", "Bearer", "https://resource1.com", 9999999999999)
	if err != nil {
		t.Fatalf("insert account 1: %v", err)
	}
	_, err = db.Exec(`
		INSERT INTO accounts (id, access_token, refresh_token, token_type, resource_url, expiry_date)
		VALUES (?, ?, ?, ?, ?, ?)`,
		"pre-pop-2", "access-token-2", "refresh-token-2", "Bearer", "https://resource2.com", 9999999999999)
	if err != nil {
		t.Fatalf("insert account 2: %v", err)
	}

	// Insert request counts
	_, err = db.Exec(`
		INSERT INTO request_counts (account_id, date, count) VALUES (?, ?, ?)`,
		"pre-pop-1", today, 42)
	if err != nil {
		t.Fatalf("insert request count: %v", err)
	}
	_, err = db.Exec(`
		INSERT INTO request_counts (account_id, date, count) VALUES (?, ?, ?)`,
		"pre-pop-2", today, 100)
	if err != nil {
		t.Fatalf("insert request count 2: %v", err)
	}

	// Insert token usage
	_, err = db.Exec(`
		INSERT INTO token_usage (account_id, date, input_tokens, output_tokens) VALUES (?, ?, ?, ?)`,
		"pre-pop-1", today, 500, 1000)
	if err != nil {
		t.Fatalf("insert token usage: %v", err)
	}

	// Insert failed accounts
	_, err = db.Exec(`
		INSERT INTO failed_accounts (account_id, failed_date) VALUES (?, ?)`,
		"pre-pop-1", today)
	if err != nil {
		t.Fatalf("insert failed account: %v", err)
	}
	// Insert old failed account (should be ignored by ResetDailyFailures but still in DB)
	_, err = db.Exec(`
		INSERT INTO failed_accounts (account_id, failed_date) VALUES (?, ?)`,
		"pre-pop-old", yesterday)
	if err != nil {
		t.Fatalf("insert old failed account: %v", err)
	}

	// Create Manager - should load all data
	mgr, err := state.New(db, "", newTestLogger())
	if err != nil {
		t.Fatalf("state.New: %v", err)
	}

	// Verify accounts
	acc1 := mgr.GetAccount("pre-pop-1")
	if acc1 == nil {
		t.Fatal("expected pre-pop-1 account to be loaded")
	}
	if acc1.AccessToken != "access-token-1" || acc1.RefreshToken != "refresh-token-1" {
		t.Errorf("account 1 mismatch: got %+v", acc1)
	}

	acc2 := mgr.GetAccount("pre-pop-2")
	if acc2 == nil {
		t.Fatal("expected pre-pop-2 account to be loaded")
	}

	// Verify request counts
	if mgr.GetRequestCount("pre-pop-1") != 42 {
		t.Errorf("pre-pop-1 request count: got %d, want 42", mgr.GetRequestCount("pre-pop-1"))
	}
	if mgr.GetRequestCount("pre-pop-2") != 100 {
		t.Errorf("pre-pop-2 request count: got %d, want 100", mgr.GetRequestCount("pre-pop-2"))
	}

	// Verify token usage
	in, out := mgr.GetTokenUsage("pre-pop-1")
	if in != 500 || out != 1000 {
		t.Errorf("pre-pop-1 token usage: got (%d, %d), want (500, 1000)", in, out)
	}

	// Verify failed accounts (today's should be loaded, yesterday's should also be in memory until reset)
	if !mgr.IsAccountFailed("pre-pop-1") {
		t.Error("pre-pop-1 should be marked as failed")
	}
	if !mgr.IsAccountFailed("pre-pop-old") {
		t.Error("pre-pop-old should be marked as failed (loaded from yesterday)")
	}
	if mgr.IsAccountFailed("pre-pop-2") {
		t.Error("pre-pop-2 should not be marked as failed")
	}
}

func TestConcurrentFlushAndMutations(t *testing.T) {
	mgr, _ := newTestManager(t)

	const goroutines = 20
	const iterations = 10

	var wg sync.WaitGroup

	// Mutators
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			accountID := fmt.Sprintf("mutator-%d", idx)
			for j := 0; j < iterations; j++ {
				mgr.IncrementRequestCount(accountID)
				mgr.AddTokenUsage(accountID, int64(j), int64(j*2))
				mgr.SetAccount(&state.AccountCredentials{
					ID:          accountID,
					AccessToken: fmt.Sprintf("token-%d-%d", idx, j),
				})
			}
		}(i)
	}

	// Flushers
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < iterations; j++ {
				_ = mgr.Flush(context.Background())
			}
		}()
	}

	wg.Wait()
	// If we get here without data races (detected by -race), the test passes.
}

func TestAcquireAccountLockSerializes(t *testing.T) {
	mgr, _ := newTestManager(t)

	accountID := "lock-test-account"
	var counter int64
	var wg sync.WaitGroup

	// Two goroutines both try to acquire the lock for the same account
	// and increment a shared counter. Due to serialization, counter should be 2.
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			mgr.AcquireAccountLock(accountID)
			counter++
			// Small delay to increase chance of race if not serialized
			time.Sleep(10 * time.Millisecond)
			mgr.ReleaseAccountLock(accountID)
		}()
	}

	wg.Wait()

	if counter != 2 {
		t.Errorf("expected counter to be 2 (serialized), got %d", counter)
	}
}
