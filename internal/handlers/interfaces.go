package handlers

import (
	"context"
	"encoding/json"
	"io"

	"github.com/polystree/qwen-code-oai-proxy/internal/qwen"
	"github.com/polystree/qwen-code-oai-proxy/internal/state"
)

// ChatCompleter defines the interface for chat completion operations.
type ChatCompleter interface {
	ChatCompletions(ctx context.Context, req *qwen.ChatCompletionRequest) (*qwen.ChatCompletionResponse, error)
	StreamChatCompletions(ctx context.Context, req *qwen.ChatCompletionRequest, w io.Writer) error
}

// ModelLister defines the interface for listing available models.
type ModelLister interface {
	ListModels() *qwen.ModelListResponse
}

// WebSearcher defines the interface for web search functionality.
type WebSearcher interface {
	WebSearch(ctx context.Context, query string, page, rows int) (json.RawMessage, error)
}

// StateManager defines the interface for state management operations.
type StateManager interface {
	ListAccounts() []*state.AccountCredentials
	GetTokenUsage(accountID string) (inputTokens, outputTokens int64)
	GetRequestCount(accountID string) int64
	IsAccountFailed(accountID string) bool
	SetAccount(creds *state.AccountCredentials)
	RemoveAccount(id string)
	Flush(ctx context.Context) error
}

// AuthClient defines the interface for authentication flows.
type AuthClient interface {
	InitiateDeviceFlow(ctx context.Context) (*qwen.DeviceFlowResult, error)
	PollForToken(ctx context.Context, deviceCode, codeVerifier string) (*state.AccountCredentials, error)
}

// Compile-time interface satisfaction checks.
var (
	_ ChatCompleter = (*qwen.Client)(nil)
	_ ModelLister   = (*qwen.Client)(nil)
	_ WebSearcher   = (*qwen.Client)(nil)
	_ StateManager  = (*state.Manager)(nil)
	_ AuthClient    = (*qwen.AuthClient)(nil)
)
