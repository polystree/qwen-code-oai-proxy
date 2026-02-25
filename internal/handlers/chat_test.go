package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/polystree/qwen-code-oai-proxy/internal/config"
	"github.com/polystree/qwen-code-oai-proxy/internal/qwen"
)

func boolPtr(b bool) *bool { return &b }

func TestApplyDefaults_StreamNil_ConfigTrue(t *testing.T) {
	// Client omits stream → should get config default (true)
	cfg := &config.Config{Stream: true}
	req := &qwen.ChatCompletionRequest{}
	applyDefaults(req, cfg)

	// Simulate the stream default logic from ChatCompletions handler
	if req.Stream == nil {
		req.Stream = &cfg.Stream
	}

	if req.Stream == nil || *req.Stream != true {
		t.Errorf("expected stream=true from config default, got %v", req.Stream)
	}
}

func TestApplyDefaults_StreamNil_ConfigFalse(t *testing.T) {
	// Client omits stream → should get config default (false)
	cfg := &config.Config{Stream: false}
	req := &qwen.ChatCompletionRequest{}
	applyDefaults(req, cfg)

	if req.Stream == nil {
		req.Stream = &cfg.Stream
	}

	if req.Stream == nil || *req.Stream != false {
		t.Errorf("expected stream=false from config default, got %v", req.Stream)
	}
}

func TestApplyDefaults_StreamExplicitFalse_ConfigTrue(t *testing.T) {
	// Client explicitly sets stream=false → should be respected even if config is true
	cfg := &config.Config{Stream: true}
	req := &qwen.ChatCompletionRequest{Stream: boolPtr(false)}
	applyDefaults(req, cfg)

	if req.Stream == nil {
		req.Stream = &cfg.Stream
	}

	if req.Stream == nil || *req.Stream != false {
		t.Errorf("expected stream=false (client explicit), got %v", req.Stream)
	}
}

func TestApplyDefaults_StreamExplicitTrue_ConfigFalse(t *testing.T) {
	// Client explicitly sets stream=true → should be respected even if config is false
	cfg := &config.Config{Stream: false}
	req := &qwen.ChatCompletionRequest{Stream: boolPtr(true)}
	applyDefaults(req, cfg)

	if req.Stream == nil {
		req.Stream = &cfg.Stream
	}

	if req.Stream == nil || *req.Stream != true {
		t.Errorf("expected stream=true (client explicit), got %v", req.Stream)
	}
}

func TestApplyDefaults_StreamExplicitTrue_ConfigTrue(t *testing.T) {
	// Both client and config say true
	cfg := &config.Config{Stream: true}
	req := &qwen.ChatCompletionRequest{Stream: boolPtr(true)}
	applyDefaults(req, cfg)

	if req.Stream == nil {
		req.Stream = &cfg.Stream
	}

	if req.Stream == nil || *req.Stream != true {
		t.Errorf("expected stream=true, got %v", req.Stream)
	}
}

// ---------- HTTP Handler Tests ----------

func TestChatCompletionsHandler_NonStreaming_Success(t *testing.T) {
	// Setup
	cfg := &config.Config{
		Stream:                   false,
		DefaultModel:             "qwen3-coder-plus",
		DefaultTemperature:       0.7,
		DefaultMaxTokens:         65536,
		DefaultTopP:              0.8,
		DefaultTopK:              20,
		DefaultRepetitionPenalty: 1.05,
	}

	mock := &mockChatCompleter{
		chatResp: &qwen.ChatCompletionResponse{
			ID:      "chatcmpl-test123",
			Object:  "chat.completion",
			Created: 1234567890,
			Model:   "qwen3-coder-plus",
			Choices: []qwen.Choice{
				{
					Index: 0,
					Message: &qwen.Message{
						Role:    "assistant",
						Content: json.RawMessage(`"Hello, world!"`),
					},
					FinishReason: "stop",
				},
			},
			Usage: &qwen.Usage{
				PromptTokens:     10,
				CompletionTokens: 5,
				TotalTokens:      15,
			},
		},
	}

	handler := ChatCompletions(cfg, mock)

	// Create request
	reqBody := `{"model":"test-model","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")

	// Execute
	w := httptest.NewRecorder()
	handler(w, req)

	// Verify
	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	if w.Header().Get("Content-Type") != "application/json" {
		t.Errorf("expected Content-Type application/json, got %s", w.Header().Get("Content-Type"))
	}

	// Verify response body
	var resp qwen.ChatCompletionResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	if resp.ID != "chatcmpl-test123" {
		t.Errorf("expected ID chatcmpl-test123, got %s", resp.ID)
	}

	if len(resp.Choices) != 1 || string(resp.Choices[0].Message.Content) != `"Hello, world!"` {
		t.Errorf("unexpected choices: %+v", resp.Choices)
	}
}

func TestChatCompletionsHandler_NonStreaming_UpstreamError(t *testing.T) {
	cfg := &config.Config{
		Stream:                   false,
		DefaultModel:             "qwen3-coder-plus",
		DefaultTemperature:       0.7,
		DefaultMaxTokens:         65536,
		DefaultTopP:              0.8,
		DefaultTopK:              20,
		DefaultRepetitionPenalty: 1.05,
	}

	mock := &mockChatCompleter{
		chatErr: errors.New("upstream service unavailable"),
	}

	handler := ChatCompletions(cfg, mock)

	reqBody := `{"messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	handler(w, req)

	if w.Code != http.StatusBadGateway {
		t.Errorf("expected status 502, got %d", w.Code)
	}

	// Verify error body structure
	var errResp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("failed to unmarshal error response: %v", err)
	}

	errMap, ok := errResp["error"].(map[string]interface{})
	if !ok {
		t.Fatal("expected error object in response")
	}

	if errMap["type"] != "upstream_error" {
		t.Errorf("expected error type upstream_error, got %s", errMap["type"])
	}
}

func TestChatCompletionsHandler_Streaming_Success(t *testing.T) {
	cfg := &config.Config{
		Stream:                   false,
		DefaultModel:             "qwen3-coder-plus",
		DefaultTemperature:       0.7,
		DefaultMaxTokens:         65536,
		DefaultTopP:              0.8,
		DefaultTopK:              20,
		DefaultRepetitionPenalty: 1.05,
	}

	mock := &mockChatCompleter{
		streamFunc: func(ctx context.Context, req *qwen.ChatCompletionRequest, w io.Writer) error {
			_, _ = fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Hello\"}}]}\n\n")
			_, _ = fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"World\"}}]}\n\n")
			_, _ = fmt.Fprintf(w, "data: [DONE]\n\n")
			return nil
		},
	}

	handler := ChatCompletions(cfg, mock)

	reqBody := `{"stream":true,"messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	handler(w, req)

	// Verify SSE headers
	if w.Header().Get("Content-Type") != "text/event-stream" {
		t.Errorf("expected Content-Type text/event-stream, got %s", w.Header().Get("Content-Type"))
	}

	if w.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("expected Cache-Control no-cache, got %s", w.Header().Get("Cache-Control"))
	}

	if w.Header().Get("Connection") != "keep-alive" {
		t.Errorf("expected Connection keep-alive, got %s", w.Header().Get("Connection"))
	}

	// Verify SSE body contains expected data
	body := w.Body.String()
	if !strings.Contains(body, "data: ") {
		t.Errorf("expected SSE data in body, got: %s", body)
	}
}

func TestChatCompletionsHandler_Streaming_Error(t *testing.T) {
	cfg := &config.Config{
		Stream:                   false,
		DefaultModel:             "qwen3-coder-plus",
		DefaultTemperature:       0.7,
		DefaultMaxTokens:         65536,
		DefaultTopP:              0.8,
		DefaultTopK:              20,
		DefaultRepetitionPenalty: 1.05,
	}

	mock := &mockChatCompleter{
		streamFunc: func(ctx context.Context, req *qwen.ChatCompletionRequest, w io.Writer) error {
			return errors.New("stream connection closed")
		},
	}

	handler := ChatCompletions(cfg, mock)

	reqBody := `{"stream":true,"messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	handler(w, req)

	// Verify SSE error event is written
	body := w.Body.String()
	if !strings.Contains(body, "stream_error") {
		t.Errorf("expected stream_error in body, got: %s", body)
	}
}

func TestChatCompletionsHandler_RequestTooLarge(t *testing.T) {
	cfg := &config.Config{
		Stream:                   false,
		DefaultModel:             "qwen3-coder-plus",
		DefaultTemperature:       0.7,
		DefaultMaxTokens:         65536,
		DefaultTopP:              0.8,
		DefaultTopK:              20,
		DefaultRepetitionPenalty: 1.05,
	}

	mock := &mockChatCompleter{}
	handler := ChatCompletions(cfg, mock)

	// Create body larger than 1MB - use valid JSON with large string
	largeContent := strings.Repeat("x", 1<<20+1)
	reqBody := fmt.Sprintf(`{"messages":[{"role":"user","content":%q}]}`, largeContent)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	handler(w, req)

	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("expected status 413, got %d, body: %s", w.Code, w.Body.String())
	}

	// Verify error body
	var errResp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("failed to unmarshal error response: %v", err)
	}

	errMap, ok := errResp["error"].(map[string]interface{})
	if !ok {
		t.Fatal("expected error object in response")
	}

	if errMap["type"] != "request_too_large" {
		t.Errorf("expected error type request_too_large, got %s", errMap["type"])
	}
}

func TestChatCompletionsHandler_InvalidJSON(t *testing.T) {
	cfg := &config.Config{
		Stream:                   false,
		DefaultModel:             "qwen3-coder-plus",
		DefaultTemperature:       0.7,
		DefaultMaxTokens:         65536,
		DefaultTopP:              0.8,
		DefaultTopK:              20,
		DefaultRepetitionPenalty: 1.05,
	}

	mock := &mockChatCompleter{}
	handler := ChatCompletions(cfg, mock)

	// Create malformed JSON
	reqBody := `{"messages":[{"role":`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	handler(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d", w.Code)
	}

	// Verify error body
	var errResp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("failed to unmarshal error response: %v", err)
	}

	errMap, ok := errResp["error"].(map[string]interface{})
	if !ok {
		t.Fatal("expected error object in response")
	}

	if errMap["type"] != "invalid_request_body" {
		t.Errorf("expected error type invalid_request_body, got %s", errMap["type"])
	}
}

func TestChatCompletionsHandler_DefaultsApplied(t *testing.T) {
	cfg := &config.Config{
		Stream:                   false,
		DefaultModel:             "qwen3-coder-plus",
		DefaultTemperature:       0.7,
		DefaultMaxTokens:         65536,
		DefaultTopP:              0.8,
		DefaultTopK:              20,
		DefaultRepetitionPenalty: 1.05,
	}

	mock := &mockChatCompleter{
		chatResp: &qwen.ChatCompletionResponse{
			ID:      "chatcmpl-defaults",
			Object:  "chat.completion",
			Created: 1234567890,
			Model:   "qwen3-coder-plus",
			Choices: []qwen.Choice{
				{
					Index: 0,
					Message: &qwen.Message{
						Role:    "assistant",
						Content: json.RawMessage(`"test"`),
					},
					FinishReason: "stop",
				},
			},
		},
	}

	handler := ChatCompletions(cfg, mock)

	// Send minimal request - only messages
	reqBody := `{"messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()
	handler(w, req)

	// Verify defaults were applied to the request sent to mock
	if mock.lastRequest == nil {
		t.Fatal("expected lastRequest to be set")
	}

	if mock.lastRequest.Model != cfg.DefaultModel {
		t.Errorf("expected Model=%s, got %s", cfg.DefaultModel, mock.lastRequest.Model)
	}

	if mock.lastRequest.Temperature == nil || *mock.lastRequest.Temperature != cfg.DefaultTemperature {
		t.Errorf("expected Temperature=%.2f, got %v", cfg.DefaultTemperature, mock.lastRequest.Temperature)
	}

	if mock.lastRequest.MaxTokens == nil || *mock.lastRequest.MaxTokens != cfg.DefaultMaxTokens {
		t.Errorf("expected MaxTokens=%d, got %v", cfg.DefaultMaxTokens, mock.lastRequest.MaxTokens)
	}

	if mock.lastRequest.TopP == nil || *mock.lastRequest.TopP != cfg.DefaultTopP {
		t.Errorf("expected TopP=%.2f, got %v", cfg.DefaultTopP, mock.lastRequest.TopP)
	}

	if mock.lastRequest.TopK == nil || *mock.lastRequest.TopK != cfg.DefaultTopK {
		t.Errorf("expected TopK=%d, got %v", cfg.DefaultTopK, mock.lastRequest.TopK)
	}

	if mock.lastRequest.RepetitionPenalty == nil || *mock.lastRequest.RepetitionPenalty != cfg.DefaultRepetitionPenalty {
		t.Errorf("expected RepetitionPenalty=%.2f, got %v", cfg.DefaultRepetitionPenalty, mock.lastRequest.RepetitionPenalty)
	}
}
