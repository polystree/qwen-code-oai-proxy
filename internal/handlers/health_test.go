package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/polystree/qwen-code-oai-proxy/internal/state"
)

func TestHealth_NoAccounts(t *testing.T) {
	mgr := newMockStateManager()
	mgr.accounts = []*state.AccountCredentials{}

	startTime := time.Now()
	handler := Health(mgr, startTime)

	req := httptest.NewRequest(http.MethodGet, "/health", http.NoBody)
	w := httptest.NewRecorder()

	handler(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	if resp["status"] != "ok" {
		t.Errorf("expected status 'ok', got '%v'", resp["status"])
	}

	accounts, ok := resp["accounts"].([]interface{})
	if !ok {
		t.Errorf("expected accounts to be an array, got %T", resp["accounts"])
	}
	if len(accounts) != 0 {
		t.Errorf("expected empty accounts array, got %d accounts", len(accounts))
	}

	uptime, ok := resp["uptime_seconds"].(float64)
	if !ok {
		t.Errorf("expected uptime_seconds to be a number, got %T", resp["uptime_seconds"])
	}
	if uptime < 0 {
		t.Errorf("expected uptime_seconds >= 0, got %f", uptime)
	}
}

func TestHealth_HealthyAccount(t *testing.T) {
	mgr := newMockStateManager()
	// Set up a healthy account with token expiring far in the future
	farFuture := time.Now().Add(24 * time.Hour).UnixMilli()
	mgr.accounts = []*state.AccountCredentials{
		{
			ID:           "account-1",
			AccessToken:  "valid-token",
			RefreshToken: "refresh",
			TokenType:    "Bearer",
			ResourceURL:  "https://api.example.com",
			ExpiryDate:   farFuture,
		},
	}
	mgr.tokenUsage["account-1"] = [2]int64{1000, 500}
	mgr.requestCount["account-1"] = 10

	startTime := time.Now()
	handler := Health(mgr, startTime)

	req := httptest.NewRequest(http.MethodGet, "/health", http.NoBody)
	w := httptest.NewRecorder()

	handler(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	if resp["status"] != "ok" {
		t.Errorf("expected status 'ok', got '%v'", resp["status"])
	}

	accounts, ok := resp["accounts"].([]interface{})
	if !ok || len(accounts) != 1 {
		t.Fatalf("expected 1 account, got %d", len(accounts))
	}

	acc := accounts[0].(map[string]interface{})
	if acc["id"] != "account-1" {
		t.Errorf("expected account id 'account-1', got '%v'", acc["id"])
	}
	if acc["status"] != "healthy" {
		t.Errorf("expected status 'healthy', got '%v'", acc["status"])
	}
	if acc["requests_today"].(float64) != 10 {
		t.Errorf("expected requests_today 10, got %v", acc["requests_today"])
	}
	tokens := acc["tokens_today"].(map[string]interface{})
	if tokens["input"].(float64) != 1000 {
		t.Errorf("expected input tokens 1000, got %v", tokens["input"])
	}
	if tokens["output"].(float64) != 500 {
		t.Errorf("expected output tokens 500, got %v", tokens["output"])
	}
}

func TestHealth_FailedAccount(t *testing.T) {
	mgr := newMockStateManager()
	farFuture := time.Now().Add(24 * time.Hour).UnixMilli()
	mgr.accounts = []*state.AccountCredentials{
		{
			ID:           "account-failed",
			AccessToken:  "valid-token",
			RefreshToken: "refresh-token",
			TokenType:    "Bearer",
			ResourceURL:  "https://api.example.com",
			ExpiryDate:   farFuture,
		},
	}
	mgr.failedAccts["account-failed"] = true

	startTime := time.Now()
	handler := Health(mgr, startTime)

	req := httptest.NewRequest(http.MethodGet, "/health", http.NoBody)
	w := httptest.NewRecorder()

	handler(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	accounts := resp["accounts"].([]interface{})
	acc := accounts[0].(map[string]interface{})

	if acc["status"] != "failed" {
		t.Errorf("expected status 'failed', got '%v'", acc["status"])
	}
}

func TestHealth_ExpiredAccount(t *testing.T) {
	mgr := newMockStateManager()

	// Test case 1: ExpiryDate = 0
	mgr.accounts = []*state.AccountCredentials{
		{
			ID:           "account-expired-1",
			AccessToken:  "some-token",
			RefreshToken: "refresh-token",
			TokenType:    "Bearer",
			ResourceURL:  "https://api.example.com",
			ExpiryDate:   0,
		},
	}

	startTime := time.Now()
	handler := Health(mgr, startTime)

	req := httptest.NewRequest(http.MethodGet, "/health", http.NoBody)
	w := httptest.NewRecorder()

	handler(w, req)

	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	accounts := resp["accounts"].([]interface{})
	acc := accounts[0].(map[string]interface{})

	if acc["status"] != "expired" {
		t.Errorf("expected status 'expired' for ExpiryDate=0, got '%v'", acc["status"])
	}

	// Test case 2: AccessToken = ""
	mgr.accounts = []*state.AccountCredentials{
		{
			ID:           "account-expired-2",
			AccessToken:  "",
			RefreshToken: "refresh-token",
			TokenType:    "Bearer",
			ResourceURL:  "https://api.example.com",
			ExpiryDate:   time.Now().Add(24 * time.Hour).UnixMilli(),
		},
	}

	req = httptest.NewRequest(http.MethodGet, "/health", http.NoBody)
	w = httptest.NewRecorder()

	handler(w, req)

	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	accounts = resp["accounts"].([]interface{})
	acc = accounts[0].(map[string]interface{})

	if acc["status"] != "expired" {
		t.Errorf("expected status 'expired' for empty AccessToken, got '%v'", acc["status"])
	}
}

func TestHealth_ExpiringSoonAccount(t *testing.T) {
	mgr := newMockStateManager()

	// Set expiry to ~5 minutes from now (less than 10 minutes)
	expiringSoon := time.Now().Add(5 * time.Minute).UnixMilli()
	mgr.accounts = []*state.AccountCredentials{
		{
			ID:           "account-expiring",
			AccessToken:  "valid-token",
			RefreshToken: "refresh-token",
			TokenType:    "Bearer",
			ResourceURL:  "https://api.example.com",
			ExpiryDate:   expiringSoon,
		},
	}

	startTime := time.Now()
	handler := Health(mgr, startTime)

	req := httptest.NewRequest(http.MethodGet, "/health", http.NoBody)
	w := httptest.NewRecorder()

	handler(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	accounts := resp["accounts"].([]interface{})
	acc := accounts[0].(map[string]interface{})

	if acc["status"] != "expiring_soon" {
		t.Errorf("expected status 'expiring_soon', got '%v'", acc["status"])
	}
}

func TestHealth_MultipleAccounts(t *testing.T) {
	mgr := newMockStateManager()

	farFuture := time.Now().Add(24 * time.Hour).UnixMilli()
	expiringSoon := time.Now().Add(5 * time.Minute).UnixMilli()

	mgr.accounts = []*state.AccountCredentials{
		{
			ID:           "healthy-account",
			AccessToken:  "valid-token",
			RefreshToken: "refresh-token",
			TokenType:    "Bearer",
			ResourceURL:  "https://api.example.com",
			ExpiryDate:   farFuture,
		},
		{
			ID:           "failed-account",
			AccessToken:  "valid-token",
			RefreshToken: "refresh-token",
			TokenType:    "Bearer",
			ResourceURL:  "https://api.example.com",
			ExpiryDate:   farFuture,
		},
		{
			ID:           "expired-account",
			AccessToken:  "expired-token",
			RefreshToken: "refresh-token",
			TokenType:    "Bearer",
			ResourceURL:  "https://api.example.com",
			ExpiryDate:   0,
		},
		{
			ID:           "expiring-soon-account",
			AccessToken:  "valid-token",
			RefreshToken: "refresh-token",
			TokenType:    "Bearer",
			ResourceURL:  "https://api.example.com",
			ExpiryDate:   expiringSoon,
		},
	}

	mgr.failedAccts["failed-account"] = true
	mgr.requestCount["healthy-account"] = 5
	mgr.requestCount["failed-account"] = 3
	mgr.requestCount["expired-account"] = 2
	mgr.requestCount["expiring-soon-account"] = 1
	mgr.tokenUsage["healthy-account"] = [2]int64{100, 50}

	startTime := time.Now()
	handler := Health(mgr, startTime)

	req := httptest.NewRequest(http.MethodGet, "/health", http.NoBody)
	w := httptest.NewRecorder()

	handler(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	if resp["status"] != "ok" {
		t.Errorf("expected status 'ok', got '%v'", resp["status"])
	}

	accounts := resp["accounts"].([]interface{})
	if len(accounts) != 4 {
		t.Fatalf("expected 4 accounts, got %d", len(accounts))
	}

	// Build a map for easier testing
	accountMap := make(map[string]map[string]interface{})
	for _, a := range accounts {
		acc := a.(map[string]interface{})
		accountMap[acc["id"].(string)] = acc
	}

	// Check healthy account
	if accountMap["healthy-account"]["status"] != "healthy" {
		t.Errorf("healthy-account: expected status 'healthy', got '%v'", accountMap["healthy-account"]["status"])
	}

	// Check failed account
	if accountMap["failed-account"]["status"] != "failed" {
		t.Errorf("failed-account: expected status 'failed', got '%v'", accountMap["failed-account"]["status"])
	}

	// Check expired account
	if accountMap["expired-account"]["status"] != "expired" {
		t.Errorf("expired-account: expected status 'expired', got '%v'", accountMap["expired-account"]["status"])
	}

	// Check expiring soon account
	if accountMap["expiring-soon-account"]["status"] != "expiring_soon" {
		t.Errorf("expiring-soon-account: expected status 'expiring_soon', got '%v'", accountMap["expiring-soon-account"]["status"])
	}
}
