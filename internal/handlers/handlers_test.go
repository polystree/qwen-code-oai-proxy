package handlers

import (
	"context"
	"encoding/json"
	"io"

	"github.com/polystree/qwen-code-oai-proxy/internal/qwen"
	"github.com/polystree/qwen-code-oai-proxy/internal/state"
)

// ---------- Mock: ChatCompleter ----------

type mockChatCompleter struct {
	chatResp    *qwen.ChatCompletionResponse
	chatErr     error
	streamFunc  func(ctx context.Context, req *qwen.ChatCompletionRequest, w io.Writer) error
	lastRequest *qwen.ChatCompletionRequest
}

func (m *mockChatCompleter) ChatCompletions(ctx context.Context, req *qwen.ChatCompletionRequest) (*qwen.ChatCompletionResponse, error) {
	m.lastRequest = req
	return m.chatResp, m.chatErr
}

func (m *mockChatCompleter) StreamChatCompletions(ctx context.Context, req *qwen.ChatCompletionRequest, w io.Writer) error {
	m.lastRequest = req
	if m.streamFunc != nil {
		return m.streamFunc(ctx, req, w)
	}
	return nil
}

// ---------- Mock: ModelLister ----------

type mockModelLister struct {
	resp *qwen.ModelListResponse
}

func (m *mockModelLister) ListModels() *qwen.ModelListResponse {
	return m.resp
}

// ---------- Mock: WebSearcher ----------

type mockWebSearcher struct {
	resp json.RawMessage
	err  error
}

func (m *mockWebSearcher) WebSearch(ctx context.Context, query string, page, rows int) (json.RawMessage, error) {
	return m.resp, m.err
}

// ---------- Mock: StateManager ----------

type mockStateManager struct {
	accounts     []*state.AccountCredentials
	tokenUsage   map[string][2]int64 // accountID -> [input, output]
	requestCount map[string]int64
	failedAccts  map[string]bool
	setAccCalled *state.AccountCredentials
	flushErr     error
}

func newMockStateManager() *mockStateManager {
	return &mockStateManager{
		tokenUsage:   make(map[string][2]int64),
		requestCount: make(map[string]int64),
		failedAccts:  make(map[string]bool),
	}
}

func (m *mockStateManager) ListAccounts() []*state.AccountCredentials {
	return m.accounts
}

func (m *mockStateManager) GetTokenUsage(accountID string) (input, output int64) {
	t := m.tokenUsage[accountID]
	return t[0], t[1]
}

func (m *mockStateManager) GetRequestCount(accountID string) int64 {
	return m.requestCount[accountID]
}

func (m *mockStateManager) IsAccountFailed(accountID string) bool {
	return m.failedAccts[accountID]
}

func (m *mockStateManager) SetAccount(creds *state.AccountCredentials) {
	m.setAccCalled = creds
}

func (m *mockStateManager) Flush(ctx context.Context) error {
	return m.flushErr
}

func (m *mockStateManager) RemoveAccount(id string) {
	for i, acc := range m.accounts {
		if acc.ID == id {
			m.accounts = append(m.accounts[:i], m.accounts[i+1:]...)
			return
		}
	}
}

// ---------- Mock: AuthClient ----------

type mockAuthClient struct {
	flowResult *qwen.DeviceFlowResult
	flowErr    error
	pollCreds  *state.AccountCredentials
	pollErr    error
}

func (m *mockAuthClient) InitiateDeviceFlow(ctx context.Context) (*qwen.DeviceFlowResult, error) {
	return m.flowResult, m.flowErr
}

func (m *mockAuthClient) PollForToken(ctx context.Context, deviceCode, codeVerifier string) (*state.AccountCredentials, error) {
	return m.pollCreds, m.pollErr
}
