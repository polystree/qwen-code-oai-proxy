package handlers

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/polystree/qwen-code-oai-proxy/internal/qwen"
	"github.com/polystree/qwen-code-oai-proxy/internal/state"
)

// ---------- AuthInitiate Tests ----------

func TestAuthInitiate_Success(t *testing.T) {
	mockClient := &mockAuthClient{
		flowResult: &qwen.DeviceFlowResult{
			DeviceCode:      "test-device-code",
			VerificationURI: "https://example.com/verify",
			UserCode:        "ABCD-1234",
			ExpiresIn:       1800,
			Interval:        5,
			CodeVerifier:    "test-verifier",
		},
	}

	handler := AuthInitiate(mockClient)

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/auth/initiate", http.NoBody)

	handler(w, r)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	var result qwen.DeviceFlowResult
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	if result.DeviceCode != "test-device-code" {
		t.Errorf("expected device_code 'test-device-code', got '%s'", result.DeviceCode)
	}
	if result.VerificationURI != "https://example.com/verify" {
		t.Errorf("expected verification_uri 'https://example.com/verify', got '%s'", result.VerificationURI)
	}
	if result.UserCode != "ABCD-1234" {
		t.Errorf("expected user_code 'ABCD-1234', got '%s'", result.UserCode)
	}
}

func TestAuthInitiate_Error(t *testing.T) {
	mockClient := &mockAuthClient{
		flowErr: errors.New("auth failed"),
	}

	handler := AuthInitiate(mockClient)

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/auth/initiate", http.NoBody)

	handler(w, r)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("expected status 500, got %d", w.Code)
	}

	body := w.Body.String()
	if !strings.Contains(body, "auth_error") {
		t.Errorf("expected response to contain 'auth_error', got: %s", body)
	}
}

// ---------- AuthPoll Tests ----------

func TestAuthPoll_Success(t *testing.T) {
	mockClient := &mockAuthClient{
		pollCreds: &state.AccountCredentials{
			ID:           "poll-account-id",
			AccessToken:  "test-access-token",
			RefreshToken: "test-refresh-token",
			TokenType:    "Bearer",
			ResourceURL:  "https://api.example.com",
			ExpiryDate:   1234567890000,
		},
	}

	mockMgr := newMockStateManager()

	handler := AuthPoll(mockClient, mockMgr)

	body := map[string]string{
		"device_code":   "test-device-code",
		"code_verifier": "test-code-verifier",
		"account_id":    "my-account",
	}
	bodyBytes, _ := json.Marshal(body)

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/auth/poll", bytes.NewReader(bodyBytes))
	r.Header.Set("Content-Type", "application/json")

	handler(w, r)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	var resp map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	if resp["status"] != "authenticated" {
		t.Errorf("expected status 'authenticated', got '%s'", resp["status"])
	}
	if resp["account_id"] != "my-account" {
		t.Errorf("expected account_id 'my-account', got '%s'", resp["account_id"])
	}

	// Verify SetAccount was called
	if mockMgr.setAccCalled == nil {
		t.Error("expected SetAccount to be called, but it was not")
	} else if mockMgr.setAccCalled.ID != "my-account" {
		t.Errorf("expected account_id 'my-account' in SetAccount, got '%s'", mockMgr.setAccCalled.ID)
	}
}

func TestAuthPoll_DefaultAccountID(t *testing.T) {
	mockClient := &mockAuthClient{
		pollCreds: &state.AccountCredentials{
			ID:           "original-id",
			AccessToken:  "test-access-token",
			RefreshToken: "test-refresh-token",
			TokenType:    "Bearer",
			ResourceURL:  "https://api.example.com",
			ExpiryDate:   1234567890000,
		},
	}

	mockMgr := newMockStateManager()

	handler := AuthPoll(mockClient, mockMgr)

	// No account_id provided - should default to "default"
	body := map[string]string{
		"device_code":   "test-device-code",
		"code_verifier": "test-code-verifier",
	}
	bodyBytes, _ := json.Marshal(body)

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/auth/poll", bytes.NewReader(bodyBytes))
	r.Header.Set("Content-Type", "application/json")

	handler(w, r)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	var resp map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	if resp["account_id"] != "default" {
		t.Errorf("expected account_id 'default', got '%s'", resp["account_id"])
	}

	// Verify SetAccount was called with default ID
	if mockMgr.setAccCalled == nil {
		t.Error("expected SetAccount to be called, but it was not")
	} else if mockMgr.setAccCalled.ID != "default" {
		t.Errorf("expected account_id 'default' in SetAccount, got '%s'", mockMgr.setAccCalled.ID)
	}
}

func TestAuthPoll_MissingDeviceCode(t *testing.T) {
	mockClient := &mockAuthClient{}
	mockMgr := newMockStateManager()

	handler := AuthPoll(mockClient, mockMgr)

	// Missing device_code
	body := map[string]string{
		"code_verifier": "test-code-verifier",
	}
	bodyBytes, _ := json.Marshal(body)

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/auth/poll", bytes.NewReader(bodyBytes))
	r.Header.Set("Content-Type", "application/json")

	handler(w, r)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d", w.Code)
	}

	bodyStr := w.Body.String()
	if !strings.Contains(bodyStr, "missing_parameter") {
		t.Errorf("expected response to contain 'missing_parameter', got: %s", bodyStr)
	}
}

func TestAuthPoll_MissingCodeVerifier(t *testing.T) {
	mockClient := &mockAuthClient{}
	mockMgr := newMockStateManager()

	handler := AuthPoll(mockClient, mockMgr)

	// Missing code_verifier
	body := map[string]string{
		"device_code": "test-device-code",
	}
	bodyBytes, _ := json.Marshal(body)

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/auth/poll", bytes.NewReader(bodyBytes))
	r.Header.Set("Content-Type", "application/json")

	handler(w, r)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d", w.Code)
	}

	bodyStr := w.Body.String()
	if !strings.Contains(bodyStr, "missing_parameter") {
		t.Errorf("expected response to contain 'missing_parameter', got: %s", bodyStr)
	}
}

func TestAuthPoll_PollError(t *testing.T) {
	mockClient := &mockAuthClient{
		pollErr: errors.New("auth failed"),
	}

	mockMgr := newMockStateManager()

	handler := AuthPoll(mockClient, mockMgr)

	body := map[string]string{
		"device_code":   "test-device-code",
		"code_verifier": "test-code-verifier",
	}
	bodyBytes, _ := json.Marshal(body)

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/auth/poll", bytes.NewReader(bodyBytes))
	r.Header.Set("Content-Type", "application/json")

	handler(w, r)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected status 401, got %d", w.Code)
	}

	bodyStr := w.Body.String()
	if !strings.Contains(bodyStr, "auth_error") {
		t.Errorf("expected response to contain 'auth_error', got: %s", bodyStr)
	}
}

func TestAuthPoll_FlushError(t *testing.T) {
	mockClient := &mockAuthClient{
		pollCreds: &state.AccountCredentials{
			ID:           "test-id",
			AccessToken:  "test-access-token",
			RefreshToken: "test-refresh-token",
			TokenType:    "Bearer",
			ResourceURL:  "https://api.example.com",
			ExpiryDate:   1234567890000,
		},
	}

	mockMgr := newMockStateManager()
	mockMgr.flushErr = errors.New("persist failed")

	handler := AuthPoll(mockClient, mockMgr)

	body := map[string]string{
		"device_code":   "test-device-code",
		"code_verifier": "test-code-verifier",
		"account_id":    "my-account",
	}
	bodyBytes, _ := json.Marshal(body)

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/auth/poll", bytes.NewReader(bodyBytes))
	r.Header.Set("Content-Type", "application/json")

	handler(w, r)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("expected status 500, got %d", w.Code)
	}

	bodyStr := w.Body.String()
	if !strings.Contains(bodyStr, "persist_error") {
		t.Errorf("expected response to contain 'persist_error', got: %s", bodyStr)
	}
}

func TestAuthPoll_InvalidJSON(t *testing.T) {
	mockClient := &mockAuthClient{}
	mockMgr := newMockStateManager()

	handler := AuthPoll(mockClient, mockMgr)

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/auth/poll", strings.NewReader("not valid json"))
	r.Header.Set("Content-Type", "application/json")

	handler(w, r)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d", w.Code)
	}

	bodyStr := w.Body.String()
	if !strings.Contains(bodyStr, "invalid_request_body") {
		t.Errorf("expected response to contain 'invalid_request_body', got: %s", bodyStr)
	}
}

func TestAuthPoll_RequestTooLarge(t *testing.T) {
	mockClient := &mockAuthClient{}
	mockMgr := newMockStateManager()

	handler := AuthPoll(mockClient, mockMgr)

	// Create a valid JSON body larger than 64KB
	// Use a JSON object with a large string value
	largeValue := strings.Repeat("x", 65<<10)
	body := map[string]string{
		"device_code":   largeValue,
		"code_verifier": "test",
	}
	bodyBytes, _ := json.Marshal(body)

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/auth/poll", bytes.NewReader(bodyBytes))
	r.Header.Set("Content-Type", "application/json")

	handler(w, r)

	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("expected status 413, got %d", w.Code)
	}

	bodyStr := w.Body.String()
	if !strings.Contains(bodyStr, "request_too_large") {
		t.Errorf("expected response to contain 'request_too_large', got: %s", bodyStr)
	}
}
