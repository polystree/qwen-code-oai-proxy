package anthropic_test

import (
	"encoding/json"
	"testing"

	"github.com/polystree/qwen-code-oai-proxy/internal/anthropic"
	"github.com/polystree/qwen-code-oai-proxy/internal/qwen"
)

// Helper functions.
func boolPtr(b bool) *bool {
	return &b
}

func intPtr(i int) *int {
	return &i
}

func float64Ptr(f float64) *float64 {
	return &f
}

// =============================================================================
// TestTranslateRequest
// =============================================================================

func TestTranslateRequest(t *testing.T) {
	t.Run("nil request returns error", func(t *testing.T) {
		t.Helper()
		resp, err := anthropic.TranslateRequest(nil)
		if err == nil {
			t.Error("expected error for nil request, got nil")
		}
		if resp != nil {
			t.Error("expected nil response for nil request")
		}
	})

	t.Run("basic text message", func(t *testing.T) {
		t.Helper()
		anthropicReq := &anthropic.MessagesRequest{
			Model:     "claude-3-5-sonnet-20241022",
			MaxTokens: 1024,
			Messages: []anthropic.Message{
				{
					Role:    "user",
					Content: json.RawMessage(`"Hello, how are you?"`),
				},
			},
		}

		resp, err := anthropic.TranslateRequest(anthropicReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if resp.Model != anthropicReq.Model {
			t.Errorf("model not preserved: got %s, want %s", resp.Model, anthropicReq.Model)
		}

		if resp.MaxTokens == nil || *resp.MaxTokens != 1024 {
			t.Errorf("maxTokens not preserved: got %v", resp.MaxTokens)
		}

		if len(resp.Messages) != 1 {
			t.Errorf("expected 1 message, got %d", len(resp.Messages))
		}

		if resp.Messages[0].Role != "user" {
			t.Errorf("role not preserved: got %s, want user", resp.Messages[0].Role)
		}
	})

	t.Run("temperature topP topK preserved", func(t *testing.T) {
		t.Helper()
		temp := float64Ptr(0.7)
		topP := float64Ptr(0.9)
		topK := intPtr(100)

		anthropicReq := &anthropic.MessagesRequest{
			Model:     "claude-3-5-sonnet-20241022",
			MaxTokens: 1024,
			Messages: []anthropic.Message{
				{
					Role:    "user",
					Content: json.RawMessage(`"test"`),
				},
			},
			Temperature: temp,
			TopP:        topP,
			TopK:        topK,
		}

		resp, err := anthropic.TranslateRequest(anthropicReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if resp.Temperature == nil || *resp.Temperature != 0.7 {
			t.Errorf("temperature not preserved: got %v", resp.Temperature)
		}

		if resp.TopP == nil || *resp.TopP != 0.9 {
			t.Errorf("topP not preserved: got %v", resp.TopP)
		}

		if resp.TopK == nil || *resp.TopK != 100 {
			t.Errorf("topK not preserved: got %v", resp.TopK)
		}
	})

	t.Run("system message as string", func(t *testing.T) {
		t.Helper()
		anthropicReq := &anthropic.MessagesRequest{
			Model:     "claude-3-5-sonnet-20241022",
			MaxTokens: 1024,
			System:    json.RawMessage(`"You are a helpful assistant."`),
			Messages: []anthropic.Message{
				{
					Role:    "user",
					Content: json.RawMessage(`"Hello"`),
				},
			},
		}

		resp, err := anthropic.TranslateRequest(anthropicReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if len(resp.Messages) != 2 {
			t.Fatalf("expected 2 messages (system + user), got %d", len(resp.Messages))
		}

		if resp.Messages[0].Role != "system" {
			t.Errorf("first message should be system, got %s", resp.Messages[0].Role)
		}

		// The system content is stored as JSON-escaped string
		// So we need to unmarshal it twice to get the actual text
		var content string
		if err := json.Unmarshal(resp.Messages[0].Content, &content); err != nil {
			t.Fatalf("failed to unmarshal system content: %v", err)
		}
		// First unmarshal gives us "You are a helpful assistant." (with quotes)
		// Second unmarshal gives us the actual text
		var actualContent string
		if err := json.Unmarshal([]byte(content), &actualContent); err != nil {
			t.Fatalf("failed to unmarshal inner content: %v", err)
		}
		if actualContent != "You are a helpful assistant." {
			t.Errorf("system content not preserved: got %s, want %s", actualContent, "You are a helpful assistant.")
		}
	})

	t.Run("system message as array of SystemBlock", func(t *testing.T) {
		t.Helper()
		systemBlocks := []map[string]string{
			{"type": "text", "text": "Part 1. "},
			{"type": "text", "text": "Part 2."},
		}
		systemJSON, _ := json.Marshal(systemBlocks)

		anthropicReq := &anthropic.MessagesRequest{
			Model:     "claude-3-5-sonnet-20241022",
			MaxTokens: 1024,
			System:    systemJSON,
			Messages: []anthropic.Message{
				{
					Role:    "user",
					Content: json.RawMessage(`"Hello"`),
				},
			},
		}

		resp, err := anthropic.TranslateRequest(anthropicReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		var content string
		if err := json.Unmarshal(resp.Messages[0].Content, &content); err != nil {
			t.Fatalf("failed to unmarshal system content: %v", err)
		}
		if content != "Part 1. Part 2." {
			t.Errorf("system blocks not concatenated: got %s", content)
		}
	})

	t.Run("stream true sets StreamOptions", func(t *testing.T) {
		t.Helper()
		stream := boolPtr(true)

		anthropicReq := &anthropic.MessagesRequest{
			Model:     "claude-3-5-sonnet-20241022",
			MaxTokens: 1024,
			Stream:    stream,
			Messages: []anthropic.Message{
				{
					Role:    "user",
					Content: json.RawMessage(`"Hello"`),
				},
			},
		}

		resp, err := anthropic.TranslateRequest(anthropicReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if resp.Stream == nil || !*resp.Stream {
			t.Error("stream not preserved")
		}

		if resp.StreamOptions == nil || !resp.StreamOptions.IncludeUsage {
			t.Error("StreamOptions.IncludeUsage should be true")
		}
	})

	t.Run("thinking config enabled sets EnableThinking", func(t *testing.T) {
		t.Helper()
		anthropicReq := &anthropic.MessagesRequest{
			Model:     "claude-3-5-sonnet-20241022",
			MaxTokens: 1024,
			Thinking: &anthropic.ThinkingConfig{
				Type:         "enabled",
				BudgetTokens: 1024,
			},
			Messages: []anthropic.Message{
				{
					Role:    "user",
					Content: json.RawMessage(`"Hello"`),
				},
			},
		}

		resp, err := anthropic.TranslateRequest(anthropicReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if resp.EnableThinking == nil || !*resp.EnableThinking {
			t.Error("EnableThinking should be true")
		}
		if resp.ThinkingBudgetTokens == nil {
			t.Error("ThinkingBudgetTokens should be set")
		} else if *resp.ThinkingBudgetTokens != 1024 {
			t.Errorf("ThinkingBudgetTokens = %d, want 1024", *resp.ThinkingBudgetTokens)
		}
	})

	t.Run("stop sequences mapped to stop", func(t *testing.T) {
		t.Helper()
		anthropicReq := &anthropic.MessagesRequest{
			Model:         "claude-3-5-sonnet-20241022",
			MaxTokens:     1024,
			StopSequences: []string{"STOP", "END"},
			Messages: []anthropic.Message{
				{
					Role:    "user",
					Content: json.RawMessage(`"Hello"`),
				},
			},
		}

		resp, err := anthropic.TranslateRequest(anthropicReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if len(resp.Stop) != 2 || resp.Stop[0] != "STOP" || resp.Stop[1] != "END" {
			t.Errorf("stop sequences not preserved: got %v", resp.Stop)
		}
	})

	t.Run("multiple text content blocks", func(t *testing.T) {
		t.Helper()
		contentBlocks := []map[string]string{
			{"type": "text", "text": "Hello "},
			{"type": "text", "text": "world!"},
		}
		contentJSON, _ := json.Marshal(contentBlocks)

		anthropicReq := &anthropic.MessagesRequest{
			Model:     "claude-3-5-sonnet-20241022",
			MaxTokens: 1024,
			Messages: []anthropic.Message{
				{
					Role:    "user",
					Content: contentJSON,
				},
			},
		}

		resp, err := anthropic.TranslateRequest(anthropicReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		var parts []qwen.ContentPart
		if err := json.Unmarshal(resp.Messages[0].Content, &parts); err != nil {
			t.Fatalf("failed to unmarshal content parts: %v", err)
		}

		if len(parts) != 2 {
			t.Errorf("expected 2 parts, got %d", len(parts))
		}

		if parts[0].Text != "Hello " || parts[1].Text != "world!" {
			t.Errorf("text content not preserved: %v", parts)
		}
	})

	t.Run("image content converted to data URL", func(t *testing.T) {
		t.Helper()
		contentBlocks := []map[string]interface{}{
			{
				"type": "image",
				"source": map[string]string{
					"type":       "base64",
					"media_type": "image/jpeg",
					"data":       "SGVsbG8gV29ybGQ=",
				},
			},
		}
		contentJSON, _ := json.Marshal(contentBlocks)

		anthropicReq := &anthropic.MessagesRequest{
			Model:     "claude-3-5-sonnet-20241022",
			MaxTokens: 1024,
			Messages: []anthropic.Message{
				{
					Role:    "user",
					Content: contentJSON,
				},
			},
		}

		resp, err := anthropic.TranslateRequest(anthropicReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		var parts []qwen.ContentPart
		if err := json.Unmarshal(resp.Messages[0].Content, &parts); err != nil {
			t.Fatalf("failed to unmarshal content parts: %v", err)
		}

		if len(parts) != 1 || parts[0].Type != "image_url" {
			t.Errorf("expected 1 image_url part, got %v", parts)
		}

		expectedURL := "data:image/jpeg;base64,SGVsbG8gV29ybGQ="
		if parts[0].ImageURL == nil || parts[0].ImageURL.URL != expectedURL {
			t.Errorf("image URL not correct: got %s", parts[0].ImageURL.URL)
		}
	})

	t.Run("tool_use blocks mapped to ToolCalls", func(t *testing.T) {
		t.Helper()
		contentBlocks := []map[string]interface{}{
			{
				"type": "tool_use",
				"id":   "toolu_123",
				"name": "get_weather",
				"input": map[string]string{
					"location": "San Francisco",
				},
			},
		}
		contentJSON, _ := json.Marshal(contentBlocks)

		anthropicReq := &anthropic.MessagesRequest{
			Model:     "claude-3-5-sonnet-20241022",
			MaxTokens: 1024,
			Messages: []anthropic.Message{
				{
					Role:    "assistant",
					Content: contentJSON,
				},
			},
		}

		resp, err := anthropic.TranslateRequest(anthropicReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if len(resp.Messages[0].ToolCalls) != 1 {
			t.Fatalf("expected 1 tool call, got %d", len(resp.Messages[0].ToolCalls))
		}

		tc := resp.Messages[0].ToolCalls[0]
		if tc.ID != "toolu_123" {
			t.Errorf("tool call ID not preserved: got %s", tc.ID)
		}
		if tc.Function.Name != "get_weather" {
			t.Errorf("tool call name not preserved: got %s", tc.Function.Name)
		}
	})

	t.Run("tool_result blocks become separate messages", func(t *testing.T) {
		t.Helper()
		contentBlocks := []map[string]interface{}{
			{
				"type":        "tool_result",
				"tool_use_id": "toolu_123",
				"content":     "The weather is sunny.",
			},
		}
		contentJSON, _ := json.Marshal(contentBlocks)

		anthropicReq := &anthropic.MessagesRequest{
			Model:     "claude-3-5-sonnet-20241022",
			MaxTokens: 1024,
			Messages: []anthropic.Message{
				{
					Role:    "user",
					Content: contentJSON,
				},
			},
		}

		resp, err := anthropic.TranslateRequest(anthropicReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// When content has only tool_result (no text or tool_use),
		// only the tool message is returned (no primary message created)
		if len(resp.Messages) != 1 {
			t.Fatalf("expected 1 message, got %d", len(resp.Messages))
		}

		// Should be tool message
		if resp.Messages[0].Role != "tool" {
			t.Errorf("message should be tool, got %s", resp.Messages[0].Role)
		}

		if resp.Messages[0].ToolCallID != "toolu_123" {
			t.Errorf("ToolCallID not preserved: got %s", resp.Messages[0].ToolCallID)
		}

		// The tool content is JSON-escaped string, so we need to unmarshal twice
		var content string
		if err := json.Unmarshal(resp.Messages[0].Content, &content); err != nil {
			t.Fatalf("failed to unmarshal tool content: %v", err)
		}

		// content now has quotes, need to unmarshal again to get actual text
		var actualContent string
		if err := json.Unmarshal([]byte(content), &actualContent); err != nil {
			// If double-parse fails, the content might be stored differently
			actualContent = content
		}

		if actualContent != "The weather is sunny." {
			t.Errorf("tool content not preserved: got %q, want %q", actualContent, "The weather is sunny.")
		}
	})

	t.Run("tools mapping", func(t *testing.T) {
		t.Helper()
		tools := []anthropic.Tool{
			{
				Name:        "get_weather",
				Description: "Get the weather for a location",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"location":{"type":"string"}}}`),
			},
		}

		anthropicReq := &anthropic.MessagesRequest{
			Model:     "claude-3-5-sonnet-20241022",
			MaxTokens: 1024,
			Tools:     tools,
			Messages: []anthropic.Message{
				{
					Role:    "user",
					Content: json.RawMessage(`"Hello"`),
				},
			},
		}

		resp, err := anthropic.TranslateRequest(anthropicReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if len(resp.Tools) != 1 {
			t.Fatalf("expected 1 tool, got %d", len(resp.Tools))
		}

		tool := resp.Tools[0]
		if tool.Type != "function" {
			t.Errorf("tool type should be function, got %s", tool.Type)
		}
		if tool.Function.Name != "get_weather" {
			t.Errorf("tool name not preserved: got %s", tool.Function.Name)
		}
		if tool.Function.Description != "Get the weather for a location" {
			t.Errorf("tool description not preserved: got %s", tool.Function.Description)
		}
	})

	t.Run("tool_choice auto", func(t *testing.T) {
		t.Helper()
		anthropicReq := &anthropic.MessagesRequest{
			Model:     "claude-3-5-sonnet-20241022",
			MaxTokens: 1024,
			ToolChoice: &anthropic.ToolChoice{
				Type: "auto",
			},
			Messages: []anthropic.Message{
				{
					Role:    "user",
					Content: json.RawMessage(`"Hello"`),
				},
			},
		}

		resp, err := anthropic.TranslateRequest(anthropicReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if string(resp.ToolChoice) != `"auto"` {
			t.Errorf("tool_choice auto not preserved: got %s", resp.ToolChoice)
		}
	})

	t.Run("tool_choice any", func(t *testing.T) {
		t.Helper()
		anthropicReq := &anthropic.MessagesRequest{
			Model:     "claude-3-5-sonnet-20241022",
			MaxTokens: 1024,
			ToolChoice: &anthropic.ToolChoice{
				Type: "any",
			},
			Messages: []anthropic.Message{
				{
					Role:    "user",
					Content: json.RawMessage(`"Hello"`),
				},
			},
		}

		resp, err := anthropic.TranslateRequest(anthropicReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if string(resp.ToolChoice) != `"required"` {
			t.Errorf("tool_choice any should map to required: got %s", resp.ToolChoice)
		}
	})

	t.Run("tool_choice tool with name", func(t *testing.T) {
		t.Helper()
		anthropicReq := &anthropic.MessagesRequest{
			Model:     "claude-3-5-sonnet-20241022",
			MaxTokens: 1024,
			ToolChoice: &anthropic.ToolChoice{
				Type: "tool",
				Name: "get_weather",
			},
			Messages: []anthropic.Message{
				{
					Role:    "user",
					Content: json.RawMessage(`"Hello"`),
				},
			},
		}

		resp, err := anthropic.TranslateRequest(anthropicReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		var toolChoiceObj map[string]interface{}
		if err := json.Unmarshal(resp.ToolChoice, &toolChoiceObj); err != nil {
			t.Fatalf("failed to unmarshal tool_choice: %v", err)
		}

		if toolChoiceObj["type"] != "function" {
			t.Errorf("tool_choice type should be function, got %v", toolChoiceObj["type"])
		}

		fn := toolChoiceObj["function"].(map[string]interface{})
		if fn["name"] != "get_weather" {
			t.Errorf("tool_choice function name not preserved: got %v", fn["name"])
		}
	})

	t.Run("mixed content text and tool_result", func(t *testing.T) {
		t.Helper()
		contentBlocks := []map[string]interface{}{
			{
				"type": "text",
				"text": "I'll check the weather.",
			},
			{
				"type":        "tool_result",
				"tool_use_id": "toolu_123",
				"content":     "Sunny today!",
			},
		}
		contentJSON, _ := json.Marshal(contentBlocks)

		anthropicReq := &anthropic.MessagesRequest{
			Model:     "claude-3-5-sonnet-20241022",
			MaxTokens: 1024,
			Messages: []anthropic.Message{
				{
					Role:    "assistant",
					Content: contentJSON,
				},
			},
		}

		resp, err := anthropic.TranslateRequest(anthropicReq)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// Should have assistant message + tool message
		if len(resp.Messages) != 2 {
			t.Fatalf("expected 2 messages, got %d", len(resp.Messages))
		}

		// First should be assistant message with text
		if resp.Messages[0].Role != "assistant" {
			t.Errorf("first message should be assistant, got %s", resp.Messages[0].Role)
		}

		var parts []qwen.ContentPart
		if err := json.Unmarshal(resp.Messages[0].Content, &parts); err != nil {
			t.Fatalf("failed to unmarshal content: %v", err)
		}
		if len(parts) != 1 || parts[0].Text != "I'll check the weather." {
			t.Errorf("text part not correct: %v", parts)
		}

		// Second should be tool message
		if resp.Messages[1].Role != "tool" {
			t.Errorf("second message should be tool, got %s", resp.Messages[1].Role)
		}
	})
}

// =============================================================================
// TestTranslateResponse
// =============================================================================

func TestTranslateResponse(t *testing.T) {
	t.Run("nil response returns nil", func(t *testing.T) {
		t.Helper()
		resp := anthropic.TranslateResponse(nil)
		if resp != nil {
			t.Error("expected nil for nil input")
		}
	})

	t.Run("basic text response", func(t *testing.T) {
		t.Helper()
		qwenResp := &qwen.ChatCompletionResponse{
			ID:    "chatcmpl-123",
			Model: "qwen-2.5",
			Choices: []qwen.Choice{
				{
					Index: 0,
					Message: &qwen.Message{
						Role:    "assistant",
						Content: json.RawMessage(`"Hello, how can I help you?"`),
					},
					FinishReason: "stop",
				},
			},
		}

		resp := anthropic.TranslateResponse(qwenResp)
		if resp == nil {
			t.Fatal("expected non-nil response")
		}

		if resp.ID != "chatcmpl-123" {
			t.Errorf("ID not preserved: got %s", resp.ID)
		}

		if resp.Model != "qwen-2.5" {
			t.Errorf("model not preserved: got %s", resp.Model)
		}

		if len(resp.Content) != 1 {
			t.Fatalf("expected 1 content block, got %d", len(resp.Content))
		}

		if resp.Content[0].Type != "text" {
			t.Errorf("content type should be text, got %s", resp.Content[0].Type)
		}

		if resp.Content[0].Text != "Hello, how can I help you?" {
			t.Errorf("text content not preserved: got %s", resp.Content[0].Text)
		}

		if resp.StopReason == nil || *resp.StopReason != "end_turn" {
			t.Errorf("stop_reason should be end_turn, got %v", resp.StopReason)
		}
	})

	t.Run("finish_reason stop maps to end_turn", func(t *testing.T) {
		t.Helper()
		qwenResp := &qwen.ChatCompletionResponse{
			ID:    "chatcmpl-123",
			Model: "qwen-2.5",
			Choices: []qwen.Choice{
				{
					Index: 0,
					Message: &qwen.Message{
						Role:    "assistant",
						Content: json.RawMessage(`"Hello"`),
					},
					FinishReason: "stop",
				},
			},
		}

		resp := anthropic.TranslateResponse(qwenResp)
		if resp.StopReason == nil || *resp.StopReason != "end_turn" {
			t.Errorf("stop_reason should be end_turn, got %v", resp.StopReason)
		}
	})

	t.Run("finish_reason length maps to max_tokens", func(t *testing.T) {
		t.Helper()
		qwenResp := &qwen.ChatCompletionResponse{
			ID:    "chatcmpl-123",
			Model: "qwen-2.5",
			Choices: []qwen.Choice{
				{
					Index: 0,
					Message: &qwen.Message{
						Role:    "assistant",
						Content: json.RawMessage(`"Hello"`),
					},
					FinishReason: "length",
				},
			},
		}

		resp := anthropic.TranslateResponse(qwenResp)
		if resp.StopReason == nil || *resp.StopReason != "max_tokens" {
			t.Errorf("stop_reason should be max_tokens, got %v", resp.StopReason)
		}
	})

	t.Run("finish_reason tool_calls maps to tool_use", func(t *testing.T) {
		t.Helper()
		qwenResp := &qwen.ChatCompletionResponse{
			ID:    "chatcmpl-123",
			Model: "qwen-2.5",
			Choices: []qwen.Choice{
				{
					Index: 0,
					Message: &qwen.Message{
						Role:    "assistant",
						Content: json.RawMessage(`""`),
						ToolCalls: []qwen.ToolCall{
							{
								ID:   "toolu_123",
								Type: "function",
								Function: qwen.FunctionCall{
									Name:      "get_weather",
									Arguments: `{"location":"SF"}`,
								},
							},
						},
					},
					FinishReason: "tool_calls",
				},
			},
		}

		resp := anthropic.TranslateResponse(qwenResp)
		if resp.StopReason == nil || *resp.StopReason != "tool_use" {
			t.Errorf("stop_reason should be tool_use, got %v", resp.StopReason)
		}
	})

	t.Run("tool calls in response", func(t *testing.T) {
		t.Helper()
		qwenResp := &qwen.ChatCompletionResponse{
			ID:    "chatcmpl-123",
			Model: "qwen-2.5",
			Choices: []qwen.Choice{
				{
					Index: 0,
					Message: &qwen.Message{
						Role:    "assistant",
						Content: json.RawMessage(`""`),
						ToolCalls: []qwen.ToolCall{
							{
								ID:   "toolu_123",
								Type: "function",
								Function: qwen.FunctionCall{
									Name:      "get_weather",
									Arguments: `{"location":"San Francisco"}`,
								},
							},
						},
					},
					FinishReason: "stop",
				},
			},
		}

		resp := anthropic.TranslateResponse(qwenResp)
		if len(resp.Content) != 1 {
			t.Fatalf("expected 1 content block, got %d", len(resp.Content))
		}

		if resp.Content[0].Type != "tool_use" {
			t.Errorf("content type should be tool_use, got %s", resp.Content[0].Type)
		}

		if resp.Content[0].ID != "toolu_123" {
			t.Errorf("tool_use ID not preserved: got %s", resp.Content[0].ID)
		}

		if resp.Content[0].Name != "get_weather" {
			t.Errorf("tool_use name not preserved: got %s", resp.Content[0].Name)
		}

		// Check input is valid JSON
		var input map[string]interface{}
		if err := json.Unmarshal(resp.Content[0].Input, &input); err != nil {
			t.Errorf("tool_use input not valid JSON: %v", err)
		}
		if input["location"] != "San Francisco" {
			t.Errorf("tool_use input not correct: %v", input)
		}
	})

	t.Run("usage mapping", func(t *testing.T) {
		t.Helper()
		qwenResp := &qwen.ChatCompletionResponse{
			ID:    "chatcmpl-123",
			Model: "qwen-2.5",
			Choices: []qwen.Choice{
				{
					Index: 0,
					Message: &qwen.Message{
						Role:    "assistant",
						Content: json.RawMessage(`"Hello"`),
					},
					FinishReason: "stop",
				},
			},
			Usage: &qwen.Usage{
				PromptTokens:     100,
				CompletionTokens: 50,
				TotalTokens:      150,
			},
		}

		resp := anthropic.TranslateResponse(qwenResp)
		if resp.Usage.InputTokens != 100 {
			t.Errorf("input_tokens should be 100, got %d", resp.Usage.InputTokens)
		}
		if resp.Usage.OutputTokens != 50 {
			t.Errorf("output_tokens should be 50, got %d", resp.Usage.OutputTokens)
		}
	})

	t.Run("empty ID generates msg_ prefixed ID", func(t *testing.T) {
		t.Helper()
		qwenResp := &qwen.ChatCompletionResponse{
			ID:    "",
			Model: "qwen-2.5",
			Choices: []qwen.Choice{
				{
					Index: 0,
					Message: &qwen.Message{
						Role:    "assistant",
						Content: json.RawMessage(`"Hello"`),
					},
					FinishReason: "stop",
				},
			},
		}

		resp := anthropic.TranslateResponse(qwenResp)
		if resp.ID == "" {
			t.Error("ID should not be empty")
		}
		if len(resp.ID) < 5 || resp.ID[:4] != "msg_" {
			t.Errorf("ID should be prefixed with msg_, got %s", resp.ID)
		}
	})

	t.Run("model preserved", func(t *testing.T) {
		t.Helper()
		qwenResp := &qwen.ChatCompletionResponse{
			ID:    "chatcmpl-123",
			Model: "qwen-2.5-7b-instruct",
			Choices: []qwen.Choice{
				{
					Index: 0,
					Message: &qwen.Message{
						Role:    "assistant",
						Content: json.RawMessage(`"Hello"`),
					},
					FinishReason: "stop",
				},
			},
		}

		resp := anthropic.TranslateResponse(qwenResp)
		if resp.Model != "qwen-2.5-7b-instruct" {
			t.Errorf("model not preserved: got %s", resp.Model)
		}
	})

	t.Run("reasoning content produces thinking block", func(t *testing.T) {
		t.Helper()
		qwenResp := &qwen.ChatCompletionResponse{
			ID:    "chatcmpl-test-reasoning",
			Model: "qwq-32b",
			Choices: []qwen.Choice{
				{
					Message: &qwen.Message{
						Role:             "assistant",
						Content:          json.RawMessage(`"The answer is 4."`),
						ReasoningContent: "Let me think... 2+2=4",
					},
					FinishReason: "stop",
				},
			},
			Usage: &qwen.Usage{PromptTokens: 10, CompletionTokens: 30},
		}

		resp := anthropic.TranslateResponse(qwenResp)
		if resp == nil {
			t.Fatal("expected non-nil response")
		}

		// Should have 2 content blocks: thinking first, then text
		if len(resp.Content) != 2 {
			t.Fatalf("expected 2 content blocks, got %d", len(resp.Content))
		}
		if resp.Content[0].Type != "thinking" {
			t.Errorf("first block type = %q, want thinking", resp.Content[0].Type)
		}
		if resp.Content[0].Thinking != "Let me think... 2+2=4" {
			t.Errorf("thinking content = %q", resp.Content[0].Thinking)
		}
		if resp.Content[0].Signature == "" {
			t.Error("thinking block should have non-empty signature")
		}
		if resp.Content[1].Type != "text" {
			t.Errorf("second block type = %q, want text", resp.Content[1].Type)
		}
		if resp.Content[1].Text != "The answer is 4." {
			t.Errorf("text content = %q", resp.Content[1].Text)
		}
	})

	t.Run("empty reasoning content not included", func(t *testing.T) {
		t.Helper()
		qwenResp := &qwen.ChatCompletionResponse{
			ID:    "chatcmpl-no-reasoning",
			Model: "qwen-max",
			Choices: []qwen.Choice{
				{
					Message: &qwen.Message{
						Role:             "assistant",
						Content:          json.RawMessage(`"Hello"`),
						ReasoningContent: "",
					},
					FinishReason: "stop",
				},
			},
			Usage: &qwen.Usage{PromptTokens: 5, CompletionTokens: 5},
		}

		resp := anthropic.TranslateResponse(qwenResp)
		if resp == nil {
			t.Fatal("expected non-nil response")
		}

		if len(resp.Content) != 1 {
			t.Fatalf("expected 1 content block, got %d", len(resp.Content))
		}
		if resp.Content[0].Type != "text" {
			t.Errorf("block type = %q, want text", resp.Content[0].Type)
		}
	})
}
