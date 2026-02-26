package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/polystree/qwen-code-oai-proxy/internal/anthropic"
	"github.com/polystree/qwen-code-oai-proxy/internal/config"
	"github.com/polystree/qwen-code-oai-proxy/internal/qwen"
)

// --- helpers ---

func anthropicTestConfig() *config.Config {
	return &config.Config{
		DefaultModel:             "qwen3-coder-plus",
		DefaultTemperature:       0.7,
		DefaultMaxTokens:         65536,
		DefaultTopP:              0.8,
		DefaultTopK:              20,
		DefaultRepetitionPenalty: 1.05,
	}
}

// boolPtr is defined in chat_test.go (same package).
func float64Ptr(f float64) *float64 { return &f }
func intPtr(i int) *int             { return &i }

func anthropicRequest(t *testing.T, handler http.HandlerFunc, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("POST", "/v1/messages", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("failed to marshal: %v", err)
	}
	return b
}

// errorBody represents the Anthropic error response format.
type errorBody struct {
	Type  string `json:"type"`
	Error struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

// sseEvent represents a parsed SSE event.
type sseEvent struct {
	Event string
	Data  string
}

// parseSSEEvents parses an SSE response body into events.
func parseSSEEvents(body string) []sseEvent {
	var events []sseEvent
	var current sseEvent
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			if current.Event != "" || current.Data != "" {
				events = append(events, current)
				current = sseEvent{}
			}
			continue
		}
		switch {
		case strings.HasPrefix(line, "event: "):
			current.Event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			current.Data = strings.TrimPrefix(line, "data: ")
		case line == "data:":
			current.Data = ""
		}
	}
	// Capture trailing event without final blank line.
	if current.Event != "" || current.Data != "" {
		events = append(events, current)
	}
	return events
}

// simpleTextResponse creates a mock ChatCompletionResponse with text content.
func simpleTextResponse(text string) *qwen.ChatCompletionResponse {
	return &qwen.ChatCompletionResponse{
		ID:    "chatcmpl-test-123",
		Model: "qwen3-coder-plus",
		Choices: []qwen.Choice{
			{
				Index: 0,
				Message: &qwen.Message{
					Role:    "assistant",
					Content: json.RawMessage(fmt.Sprintf("%q", text)),
				},
				FinishReason: "stop",
			},
		},
		Usage: &qwen.Usage{
			PromptTokens:     10,
			CompletionTokens: 5,
			TotalTokens:      15,
		},
	}
}

// --- Non-streaming tests ---

func TestAnthropicMessages_SimpleText(t *testing.T) {
	mock := &mockChatCompleter{
		chatResp: simpleTextResponse("Hello, world!"),
	}
	handler := AnthropicMessages(anthropicTestConfig(), mock)

	body := mustJSON(t, anthropic.MessagesRequest{
		Model:     "claude-3-5-sonnet-20241022",
		MaxTokens: 100,
		Messages: []anthropic.Message{
			{Role: "user", Content: json.RawMessage(`"Hello"`)},
		},
		Stream: boolPtr(false),
	})

	rec := anthropicRequest(t, handler, body)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp anthropic.MessagesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if resp.Type != "message" {
		t.Errorf("type: got %q, want %q", resp.Type, "message")
	}
	if resp.Role != "assistant" {
		t.Errorf("role: got %q, want %q", resp.Role, "assistant")
	}
	if len(resp.Content) == 0 {
		t.Fatal("expected at least 1 content block")
	}
	if resp.Content[0].Type != "text" {
		t.Errorf("content[0].type: got %q, want %q", resp.Content[0].Type, "text")
	}
	if resp.Content[0].Text != "Hello, world!" {
		t.Errorf("content[0].text: got %q, want %q", resp.Content[0].Text, "Hello, world!")
	}
	if resp.StopReason == nil || *resp.StopReason != "end_turn" {
		t.Errorf("stop_reason: got %v, want %q", resp.StopReason, "end_turn")
	}
	if resp.Usage.InputTokens != 10 {
		t.Errorf("usage.input_tokens: got %d, want %d", resp.Usage.InputTokens, 10)
	}
	if resp.Usage.OutputTokens != 5 {
		t.Errorf("usage.output_tokens: got %d, want %d", resp.Usage.OutputTokens, 5)
	}
}

func TestAnthropicMessages_MultiTurn(t *testing.T) {
	mock := &mockChatCompleter{
		chatResp: simpleTextResponse("The capital of France is Paris."),
	}
	handler := AnthropicMessages(anthropicTestConfig(), mock)

	body := mustJSON(t, anthropic.MessagesRequest{
		Model:     "claude-3-5-sonnet-20241022",
		MaxTokens: 200,
		Messages: []anthropic.Message{
			{Role: "user", Content: json.RawMessage(`"What is the capital of France?"`)},
			{Role: "assistant", Content: json.RawMessage(`"Let me think about that..."`)},
			{Role: "user", Content: json.RawMessage(`"Please answer directly."`)},
		},
		Stream: boolPtr(false),
	})

	rec := anthropicRequest(t, handler, body)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Verify translated request has all 3 messages.
	if mock.lastRequest == nil {
		t.Fatal("mock did not capture request")
	}
	if got := len(mock.lastRequest.Messages); got != 3 {
		t.Errorf("translated messages count: got %d, want 3", got)
	}

	var resp anthropic.MessagesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Content[0].Text != "The capital of France is Paris." {
		t.Errorf("unexpected response text: %q", resp.Content[0].Text)
	}
}

func TestAnthropicMessages_SystemString(t *testing.T) {
	mock := &mockChatCompleter{
		chatResp: simpleTextResponse("Bonjour!"),
	}
	handler := AnthropicMessages(anthropicTestConfig(), mock)

	body := mustJSON(t, anthropic.MessagesRequest{
		Model:     "claude-3-5-sonnet-20241022",
		MaxTokens: 100,
		System:    json.RawMessage(`"You are a French translator."`),
		Messages: []anthropic.Message{
			{Role: "user", Content: json.RawMessage(`"Hello"`)},
		},
		Stream: boolPtr(false),
	})

	rec := anthropicRequest(t, handler, body)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Verify system message was prepended to translated request.
	if mock.lastRequest == nil {
		t.Fatal("mock did not capture request")
	}
	msgs := mock.lastRequest.Messages
	if len(msgs) < 2 {
		t.Fatalf("expected at least 2 messages (system + user), got %d", len(msgs))
	}
	if msgs[0].Role != "system" {
		t.Errorf("first message role: got %q, want %q", msgs[0].Role, "system")
	}
}

func TestAnthropicMessages_SystemContentBlocks(t *testing.T) {
	mock := &mockChatCompleter{
		chatResp: simpleTextResponse("Bonjour!"),
	}
	handler := AnthropicMessages(anthropicTestConfig(), mock)

	body := mustJSON(t, anthropic.MessagesRequest{
		Model:     "claude-3-5-sonnet-20241022",
		MaxTokens: 100,
		System:    json.RawMessage(`[{"type":"text","text":"You are a French translator."}]`),
		Messages: []anthropic.Message{
			{Role: "user", Content: json.RawMessage(`"Hello"`)},
		},
		Stream: boolPtr(false),
	})

	rec := anthropicRequest(t, handler, body)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Verify system message was prepended.
	if mock.lastRequest == nil {
		t.Fatal("mock did not capture request")
	}
	if mock.lastRequest.Messages[0].Role != "system" {
		t.Errorf("first message role: got %q, want %q", mock.lastRequest.Messages[0].Role, "system")
	}
}

func TestAnthropicMessages_ToolUse(t *testing.T) {
	// Mock returns a response with tool_calls.
	mock := &mockChatCompleter{
		chatResp: &qwen.ChatCompletionResponse{
			ID:    "chatcmpl-tools-123",
			Model: "qwen3-coder-plus",
			Choices: []qwen.Choice{
				{
					Index: 0,
					Message: &qwen.Message{
						Role:    "assistant",
						Content: json.RawMessage(`""`),
						ToolCalls: []qwen.ToolCall{
							{
								ID:   "call_abc123",
								Type: "function",
								Function: qwen.FunctionCall{
									Name:      "get_weather",
									Arguments: `{"location":"San Francisco"}`,
								},
							},
						},
					},
					FinishReason: "tool_calls",
				},
			},
			Usage: &qwen.Usage{
				PromptTokens:     20,
				CompletionTokens: 15,
				TotalTokens:      35,
			},
		},
	}
	handler := AnthropicMessages(anthropicTestConfig(), mock)

	body := mustJSON(t, anthropic.MessagesRequest{
		Model:     "claude-3-5-sonnet-20241022",
		MaxTokens: 200,
		Messages: []anthropic.Message{
			{Role: "user", Content: json.RawMessage(`"What is the weather in SF?"`)},
		},
		Tools: []anthropic.Tool{
			{
				Name:        "get_weather",
				Description: "Get the weather for a location",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"location":{"type":"string"}},"required":["location"]}`),
			},
		},
		Stream: boolPtr(false),
	})

	rec := anthropicRequest(t, handler, body)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp anthropic.MessagesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if resp.StopReason == nil || *resp.StopReason != "tool_use" {
		t.Errorf("stop_reason: got %v, want %q", resp.StopReason, "tool_use")
	}

	// Find tool_use content block.
	var found bool
	for _, block := range resp.Content {
		if block.Type == "tool_use" {
			found = true
			if block.Name != "get_weather" {
				t.Errorf("tool name: got %q, want %q", block.Name, "get_weather")
			}
			if block.ID == "" {
				t.Error("tool_use block missing ID")
			}
			break
		}
	}
	if !found {
		t.Errorf("no tool_use content block found in response: %+v", resp.Content)
	}
}

func TestAnthropicMessages_ExtendedThinking(t *testing.T) {
	// Mock returns a response with reasoning_content.
	mock := &mockChatCompleter{
		chatResp: &qwen.ChatCompletionResponse{
			ID:    "chatcmpl-think-123",
			Model: "qwen3-coder-plus",
			Choices: []qwen.Choice{
				{
					Index: 0,
					Message: &qwen.Message{
						Role:             "assistant",
						ReasoningContent: "Let me think step by step...",
						Content:          json.RawMessage(`"The answer is 42."`),
					},
					FinishReason: "stop",
				},
			},
			Usage: &qwen.Usage{
				PromptTokens:     15,
				CompletionTokens: 25,
				TotalTokens:      40,
			},
		},
	}
	handler := AnthropicMessages(anthropicTestConfig(), mock)

	body := mustJSON(t, anthropic.MessagesRequest{
		Model:     "claude-3-5-sonnet-20241022",
		MaxTokens: 500,
		Messages: []anthropic.Message{
			{Role: "user", Content: json.RawMessage(`"What is the meaning of life?"`)},
		},
		Thinking: &anthropic.ThinkingConfig{
			Type:         "enabled",
			BudgetTokens: 1024,
		},
		Stream: boolPtr(false),
	})

	rec := anthropicRequest(t, handler, body)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Verify thinking was enabled in translated request.
	if mock.lastRequest == nil {
		t.Fatal("mock did not capture request")
	}
	if mock.lastRequest.EnableThinking == nil || !*mock.lastRequest.EnableThinking {
		t.Error("EnableThinking not set in translated request")
	}
	if mock.lastRequest.ThinkingBudgetTokens == nil || *mock.lastRequest.ThinkingBudgetTokens != 1024 {
		t.Errorf("ThinkingBudgetTokens: got %v, want 1024", mock.lastRequest.ThinkingBudgetTokens)
	}

	var resp anthropic.MessagesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	// Should have thinking block + text block.
	if len(resp.Content) < 2 {
		t.Fatalf("expected at least 2 content blocks (thinking + text), got %d: %+v", len(resp.Content), resp.Content)
	}

	var hasThinking, hasText bool
	for _, block := range resp.Content {
		switch block.Type {
		case "thinking":
			hasThinking = true
			if block.Thinking != "Let me think step by step..." {
				t.Errorf("thinking text: got %q, want %q", block.Thinking, "Let me think step by step...")
			}
		case "text":
			hasText = true
			if block.Text != "The answer is 42." {
				t.Errorf("text: got %q, want %q", block.Text, "The answer is 42.")
			}
		}
	}
	if !hasThinking {
		t.Error("missing thinking content block")
	}
	if !hasText {
		t.Error("missing text content block")
	}
}

// --- Streaming test ---

func TestAnthropicMessages_Streaming(t *testing.T) {
	mock := &mockChatCompleter{
		streamFunc: func(_ context.Context, _ *qwen.ChatCompletionRequest, w io.Writer) error {
			// Write OpenAI-format SSE chunks.
			chunks := []string{
				`{"id":"chatcmpl-stream-1","object":"chat.completion.chunk","created":1700000000,"model":"qwen3-coder-plus","choices":[{"index":0,"delta":{"role":"assistant","content":""},"finish_reason":null}]}`,
				`{"id":"chatcmpl-stream-1","object":"chat.completion.chunk","created":1700000000,"model":"qwen3-coder-plus","choices":[{"index":0,"delta":{"content":"Hello"},"finish_reason":null}]}`,
				`{"id":"chatcmpl-stream-1","object":"chat.completion.chunk","created":1700000000,"model":"qwen3-coder-plus","choices":[{"index":0,"delta":{"content":", world!"},"finish_reason":null}]}`,
				`{"id":"chatcmpl-stream-1","object":"chat.completion.chunk","created":1700000000,"model":"qwen3-coder-plus","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`,
			}
			for _, chunk := range chunks {
				if _, err := fmt.Fprintf(w, "data: %s\n\n", chunk); err != nil {
					return err
				}
			}
			_, err := fmt.Fprintf(w, "data: [DONE]\n\n")
			return err
		},
	}
	handler := AnthropicMessages(anthropicTestConfig(), mock)

	body := mustJSON(t, anthropic.MessagesRequest{
		Model:     "claude-3-5-sonnet-20241022",
		MaxTokens: 100,
		Messages: []anthropic.Message{
			{Role: "user", Content: json.RawMessage(`"Hello"`)},
		},
		Stream: boolPtr(true),
	})

	rec := anthropicRequest(t, handler, body)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Verify SSE content type.
	ct := rec.Header().Get("Content-Type")
	if !strings.HasPrefix(ct, "text/event-stream") {
		t.Errorf("Content-Type: got %q, want text/event-stream", ct)
	}

	// Parse SSE events.
	events := parseSSEEvents(rec.Body.String())
	if len(events) == 0 {
		t.Fatal("no SSE events received")
	}

	// Verify key event types are present.
	eventTypes := make(map[string]bool)
	var textDeltas []string
	for _, ev := range events {
		eventTypes[ev.Event] = true
		if ev.Event == "content_block_delta" {
			var delta struct {
				Delta struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"delta"`
			}
			if err := json.Unmarshal([]byte(ev.Data), &delta); err == nil && delta.Delta.Type == "text_delta" {
				textDeltas = append(textDeltas, delta.Delta.Text)
			}
		}
	}

	requiredEvents := []string{"message_start", "content_block_start", "content_block_delta", "content_block_stop", "message_delta", "message_stop"}
	for _, name := range requiredEvents {
		if !eventTypes[name] {
			t.Errorf("missing required SSE event: %s", name)
		}
	}

	// Verify we got the expected text content.
	combined := strings.Join(textDeltas, "")
	if combined != "Hello, world!" {
		t.Errorf("combined text deltas: got %q, want %q", combined, "Hello, world!")
	}

	// Verify message_delta has stop_reason.
	for _, ev := range events {
		if ev.Event == "message_delta" {
			var md struct {
				Delta struct {
					StopReason string `json:"stop_reason"`
				} `json:"delta"`
			}
			if err := json.Unmarshal([]byte(ev.Data), &md); err != nil {
				t.Errorf("failed to parse message_delta: %v", err)
			} else if md.Delta.StopReason != "end_turn" {
				t.Errorf("message_delta stop_reason: got %q, want %q", md.Delta.StopReason, "end_turn")
			}
			break
		}
	}
}

// --- Error tests ---

func TestAnthropicMessages_Error_InvalidJSON(t *testing.T) {
	mock := &mockChatCompleter{}
	handler := AnthropicMessages(anthropicTestConfig(), mock)

	rec := anthropicRequest(t, handler, []byte(`{invalid json`))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}

	var errResp errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("failed to decode error: %v", err)
	}
	if errResp.Type != "error" {
		t.Errorf("error type: got %q, want %q", errResp.Type, "error")
	}
	if errResp.Error.Type != "invalid_request_error" {
		t.Errorf("error.type: got %q, want %q", errResp.Error.Type, "invalid_request_error")
	}
}

func TestAnthropicMessages_Error_MissingMaxTokens(t *testing.T) {
	mock := &mockChatCompleter{}
	handler := AnthropicMessages(anthropicTestConfig(), mock)

	body := mustJSON(t, anthropic.MessagesRequest{
		Model: "claude-3-5-sonnet-20241022",
		// MaxTokens intentionally omitted (zero value).
		Messages: []anthropic.Message{
			{Role: "user", Content: json.RawMessage(`"Hello"`)},
		},
		Stream: boolPtr(false),
	})

	rec := anthropicRequest(t, handler, body)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}

	var errResp errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("failed to decode error: %v", err)
	}
	if errResp.Error.Type != "invalid_request_error" {
		t.Errorf("error.type: got %q, want %q", errResp.Error.Type, "invalid_request_error")
	}
	if !strings.Contains(errResp.Error.Message, "max_tokens") {
		t.Errorf("error message should mention max_tokens: got %q", errResp.Error.Message)
	}
}

func TestAnthropicMessages_Error_UpstreamAPIError(t *testing.T) {
	mock := &mockChatCompleter{
		chatErr: &qwen.APIError{
			StatusCode: 429,
			Code:       "rate_limit_exceeded",
			Message:    "Rate limit exceeded",
		},
	}
	handler := AnthropicMessages(anthropicTestConfig(), mock)

	body := mustJSON(t, anthropic.MessagesRequest{
		Model:     "claude-3-5-sonnet-20241022",
		MaxTokens: 100,
		Messages: []anthropic.Message{
			{Role: "user", Content: json.RawMessage(`"Hello"`)},
		},
		Stream: boolPtr(false),
	})

	rec := anthropicRequest(t, handler, body)

	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d: %s", rec.Code, rec.Body.String())
	}

	var errResp errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("failed to decode error: %v", err)
	}
	if errResp.Error.Type != "rate_limit_error" {
		t.Errorf("error.type: got %q, want %q", errResp.Error.Type, "rate_limit_error")
	}
}

func TestAnthropicMessages_Error_UpstreamGenericError(t *testing.T) {
	mock := &mockChatCompleter{
		chatErr: fmt.Errorf("connection refused"),
	}
	handler := AnthropicMessages(anthropicTestConfig(), mock)

	body := mustJSON(t, anthropic.MessagesRequest{
		Model:     "claude-3-5-sonnet-20241022",
		MaxTokens: 100,
		Messages: []anthropic.Message{
			{Role: "user", Content: json.RawMessage(`"Hello"`)},
		},
		Stream: boolPtr(false),
	})

	rec := anthropicRequest(t, handler, body)

	// Generic errors map to 502.
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d: %s", rec.Code, rec.Body.String())
	}

	var errResp errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("failed to decode error: %v", err)
	}
	if errResp.Error.Type != "api_error" {
		t.Errorf("error.type: got %q, want %q", errResp.Error.Type, "api_error")
	}
}

func TestAnthropicMessages_Error_RequestTooLarge(t *testing.T) {
	mock := &mockChatCompleter{}
	handler := AnthropicMessages(anthropicTestConfig(), mock)

	// Create a body > 1MB.
	largeContent := strings.Repeat("A", 1024*1024+1)
	body := []byte(fmt.Sprintf(`{"model":"test","max_tokens":100,"messages":[{"role":"user","content":%q}]}`, largeContent))

	rec := anthropicRequest(t, handler, body)

	// MaxBytesReader triggers 413 Request Entity Too Large.
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d: %s", rec.Code, rec.Body.String())
	}
}

// --- Request translation verification ---

func TestAnthropicMessages_RequestTranslation(t *testing.T) {
	mock := &mockChatCompleter{
		chatResp: simpleTextResponse("OK"),
	}
	cfg := anthropicTestConfig()
	handler := AnthropicMessages(cfg, mock)

	body := mustJSON(t, anthropic.MessagesRequest{
		Model:         "claude-3-5-sonnet-20241022",
		MaxTokens:     256,
		Temperature:   float64Ptr(0.5),
		TopP:          float64Ptr(0.9),
		TopK:          intPtr(40),
		StopSequences: []string{"STOP"},
		Messages: []anthropic.Message{
			{Role: "user", Content: json.RawMessage(`"Test"`)},
		},
		Stream: boolPtr(false),
	})

	rec := anthropicRequest(t, handler, body)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	req := mock.lastRequest
	if req == nil {
		t.Fatal("mock did not capture request")
	}

	// Model should be passed through.
	if req.Model != "claude-3-5-sonnet-20241022" {
		t.Errorf("model: got %q, want %q", req.Model, "claude-3-5-sonnet-20241022")
	}
	// MaxTokens should be set.
	if req.MaxTokens == nil || *req.MaxTokens != 256 {
		t.Errorf("max_tokens: got %v, want 256", req.MaxTokens)
	}
	// Temperature should be passed through.
	if req.Temperature == nil || *req.Temperature != 0.5 {
		t.Errorf("temperature: got %v, want 0.5", req.Temperature)
	}
	// TopP should be passed through.
	if req.TopP == nil || *req.TopP != 0.9 {
		t.Errorf("top_p: got %v, want 0.9", req.TopP)
	}
	// TopK should be passed through.
	if req.TopK == nil || *req.TopK != 40 {
		t.Errorf("top_k: got %v, want 40", req.TopK)
	}
	// Stop sequences should be set.
	if len(req.Stop) != 1 || req.Stop[0] != "STOP" {
		t.Errorf("stop: got %v, want [STOP]", req.Stop)
	}
}

func TestAnthropicMessages_DefaultsApplied(t *testing.T) {
	mock := &mockChatCompleter{
		chatResp: simpleTextResponse("OK"),
	}
	cfg := anthropicTestConfig()
	handler := AnthropicMessages(cfg, mock)

	// Minimal request - no temperature, top_p, etc.
	body := mustJSON(t, anthropic.MessagesRequest{
		Model:     "claude-3-5-sonnet-20241022",
		MaxTokens: 100,
		Messages: []anthropic.Message{
			{Role: "user", Content: json.RawMessage(`"Test"`)},
		},
		Stream: boolPtr(false),
	})

	rec := anthropicRequest(t, handler, body)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	req := mock.lastRequest
	if req == nil {
		t.Fatal("mock did not capture request")
	}

	// Defaults should be applied by applyDefaults.
	if req.Temperature == nil {
		t.Error("temperature should have a default value")
	}
	if req.TopP == nil {
		t.Error("top_p should have a default value")
	}
	if req.TopK == nil {
		t.Error("top_k should have a default value")
	}
}

// --- Streaming error test ---

func TestAnthropicMessages_Streaming_UpstreamError(t *testing.T) {
	mock := &mockChatCompleter{
		streamFunc: func(_ context.Context, _ *qwen.ChatCompletionRequest, _ io.Writer) error {
			return &qwen.APIError{
				StatusCode: 500,
				Message:    "Internal server error",
			}
		},
	}
	handler := AnthropicMessages(anthropicTestConfig(), mock)

	body := mustJSON(t, anthropic.MessagesRequest{
		Model:     "claude-3-5-sonnet-20241022",
		MaxTokens: 100,
		Messages: []anthropic.Message{
			{Role: "user", Content: json.RawMessage(`"Hello"`)},
		},
		Stream: boolPtr(true),
	})

	rec := anthropicRequest(t, handler, body)

	// For streaming, headers are already sent with 200, but the body
	// should contain an error event.
	respBody := rec.Body.String()
	if !strings.Contains(respBody, "error") {
		t.Errorf("expected error event in SSE stream, got: %s", respBody)
	}
}
