package anthropic

import (
	"encoding/json"
	"testing"
)

// Helper functions

// boolPtr is defined in translate.go

func stringPtr(s string) *string {
	return &s
}

func float64Ptr(f float64) *float64 {
	return &f
}

func intPtr(i int) *int {
	return &i
}

// TestMessagesRequest_MarshalJSON tests that a fully populated MessagesRequest serializes correctly.
func TestMessagesRequest_MarshalJSON(t *testing.T) {
	req := MessagesRequest{
		Model:         "claude-3-5-sonnet-20241022",
		Messages:      []Message{{Role: "user", Content: json.RawMessage(`"Hello"`)}},
		MaxTokens:     1024,
		System:        json.RawMessage(`"You are a helpful assistant."`),
		Stream:        boolPtr(true),
		Temperature:   float64Ptr(0.7),
		TopP:          float64Ptr(0.9),
		TopK:          intPtr(50),
		StopSequences: []string{"STOP", "END"},
		Metadata:      &Metadata{UserID: "user123"},
		Tools: []Tool{
			{
				Name:        "get_weather",
				Description: "Get the weather for a location",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"location":{"type":"string"}}}`),
			},
		},
		ToolChoice: &ToolChoice{Type: "auto"},
		Thinking:   &ThinkingConfig{Type: "enabled", BudgetTokens: 1024},
	}

	// Marshal to JSON
	data, err := json.Marshal(req)
	if err != nil {
		t.Errorf("Failed to marshal MessagesRequest: %v", err)
		return
	}

	// Unmarshal back
	var req2 MessagesRequest
	err = json.Unmarshal(data, &req2)
	if err != nil {
		t.Errorf("Failed to unmarshal MessagesRequest: %v", err)
		return
	}

	// Verify fields
	if req2.Model != req.Model {
		t.Errorf("Model mismatch: got %q, want %q", req2.Model, req.Model)
	}
	if req2.MaxTokens != req.MaxTokens {
		t.Errorf("MaxTokens mismatch: got %d, want %d", req2.MaxTokens, req.MaxTokens)
	}
	if len(req2.Messages) != len(req.Messages) {
		t.Errorf("Messages length mismatch: got %d, want %d", len(req2.Messages), len(req.Messages))
	}
	if req2.Temperature == nil || *req2.Temperature != *req.Temperature {
		t.Errorf("Temperature mismatch")
	}
	if req2.TopP == nil || *req2.TopP != *req.TopP {
		t.Errorf("TopP mismatch")
	}
	if req2.TopK == nil || *req2.TopK != *req.TopK {
		t.Errorf("TopK mismatch")
	}
	if len(req2.StopSequences) != len(req.StopSequences) {
		t.Errorf("StopSequences length mismatch")
	}
	if req2.Metadata == nil || req2.Metadata.UserID != req.Metadata.UserID {
		t.Errorf("Metadata.UserID mismatch")
	}
	if len(req2.Tools) != len(req.Tools) {
		t.Errorf("Tools length mismatch")
	}
	if req2.ToolChoice == nil || req2.ToolChoice.Type != req.ToolChoice.Type {
		t.Errorf("ToolChoice mismatch")
	}
	if req2.Thinking == nil || req2.Thinking.Type != req.Thinking.Type {
		t.Errorf("Thinking mismatch")
	}
}

// TestMessagesRequest_UnmarshalJSON tests unmarshaling a JSON string into MessagesRequest.
func TestMessagesRequest_UnmarshalJSON(t *testing.T) {
	jsonStr := `{
		"model": "claude-3-5-sonnet-20241022",
		"messages": [{"role": "user", "content": "Hello world"}],
		"max_tokens": 2048,
		"system": "You are a helpful assistant.",
		"stream": false,
		"temperature": 0.5,
		"top_p": 0.8,
		"top_k": 40,
		"stop_sequences": ["DONE"],
		"metadata": {"user_id": "testuser"},
		"tools": [{"name": "calculator", "description": "Calculate math", "input_schema": {"type": "object"}}],
		"tool_choice": {"type": "any"},
		"thinking": {"type": "disabled"}
	}`

	var req MessagesRequest
	err := json.Unmarshal([]byte(jsonStr), &req)
	if err != nil {
		t.Errorf("Failed to unmarshal MessagesRequest: %v", err)
		return
	}

	// Verify all fields
	if req.Model != "claude-3-5-sonnet-20241022" {
		t.Errorf("Model mismatch: got %q", req.Model)
	}
	if req.MaxTokens != 2048 {
		t.Errorf("MaxTokens mismatch: got %d", req.MaxTokens)
	}
	if len(req.Messages) != 1 {
		t.Errorf("Messages length: got %d", len(req.Messages))
	}
	if req.Messages[0].Role != "user" {
		t.Errorf("Messages[0].Role: got %q", req.Messages[0].Role)
	}
	if req.Stream == nil || *req.Stream != false {
		t.Errorf("Stream mismatch")
	}
	if req.Temperature == nil || *req.Temperature != 0.5 {
		t.Errorf("Temperature mismatch")
	}
	if req.TopP == nil || *req.TopP != 0.8 {
		t.Errorf("TopP mismatch")
	}
	if req.TopK == nil || *req.TopK != 40 {
		t.Errorf("TopK mismatch")
	}
	if len(req.StopSequences) != 1 || req.StopSequences[0] != "DONE" {
		t.Errorf("StopSequences mismatch")
	}
	if req.Metadata == nil || req.Metadata.UserID != "testuser" {
		t.Errorf("Metadata.UserID mismatch")
	}
	if len(req.Tools) != 1 || req.Tools[0].Name != "calculator" {
		t.Errorf("Tools mismatch")
	}
	if req.ToolChoice == nil || req.ToolChoice.Type != "any" {
		t.Errorf("ToolChoice mismatch")
	}
	if req.Thinking == nil || req.Thinking.Type != "disabled" {
		t.Errorf("Thinking mismatch")
	}
}

// TestContentBlock_TextBlock tests marshal/unmarshal a text content block.
func TestContentBlock_TextBlock(t *testing.T) {
	block := ContentBlock{
		Type: "text",
		Text: "Hello, world!",
	}

	// Marshal
	data, err := json.Marshal(block)
	if err != nil {
		t.Errorf("Failed to marshal text block: %v", err)
		return
	}

	// Verify JSON structure
	var raw map[string]interface{}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if raw["type"] != "text" {
		t.Errorf("type field mismatch: got %v", raw["type"])
	}
	if raw["text"] != "Hello, world!" {
		t.Errorf("text field mismatch: got %v", raw["text"])
	}

	// Unmarshal
	var block2 ContentBlock
	err = json.Unmarshal(data, &block2)
	if err != nil {
		t.Errorf("Failed to unmarshal text block: %v", err)
		return
	}

	if block2.Type != "text" {
		t.Errorf("Type mismatch: got %q", block2.Type)
	}
	if block2.Text != "Hello, world!" {
		t.Errorf("Text mismatch: got %q", block2.Text)
	}
}

// TestContentBlock_ToolUseBlock tests marshal/unmarshal a tool_use block.
func TestContentBlock_ToolUseBlock(t *testing.T) {
	block := ContentBlock{
		Type:  "tool_use",
		ID:    "toolu_abc123",
		Name:  "get_weather",
		Input: json.RawMessage(`{"location": "San Francisco"}`),
	}

	// Marshal
	data, err := json.Marshal(block)
	if err != nil {
		t.Errorf("Failed to marshal tool_use block: %v", err)
		return
	}

	// Verify JSON
	var raw map[string]interface{}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if raw["type"] != "tool_use" {
		t.Errorf("type mismatch: got %v", raw["type"])
	}
	if raw["id"] != "toolu_abc123" {
		t.Errorf("id mismatch: got %v", raw["id"])
	}
	if raw["name"] != "get_weather" {
		t.Errorf("name mismatch: got %v", raw["name"])
	}

	// Unmarshal
	var block2 ContentBlock
	err = json.Unmarshal(data, &block2)
	if err != nil {
		t.Errorf("Failed to unmarshal tool_use block: %v", err)
		return
	}

	if block2.Type != "tool_use" {
		t.Errorf("Type mismatch: got %q", block2.Type)
	}
	if block2.ID != "toolu_abc123" {
		t.Errorf("ID mismatch: got %q", block2.ID)
	}
	if block2.Name != "get_weather" {
		t.Errorf("Name mismatch: got %q", block2.Name)
	}
	// Note: JSON marshaler normalizes spacing (removes spaces after colons)
	// So we compare the parsed objects instead
	var inputMap map[string]interface{}
	if err := json.Unmarshal(block2.Input, &inputMap); err != nil {
		t.Errorf("Failed to parse Input as JSON: %v", err)
		return
	}
	if inputMap["location"] != "San Francisco" {
		t.Errorf("Input location mismatch: got %v", inputMap["location"])
	}
}

// TestContentBlock_ToolResultBlock tests marshal/unmarshal a tool_result block.
func TestContentBlock_ToolResultBlock(t *testing.T) {
	isError := true
	block := ContentBlock{
		Type:      "tool_result",
		ToolUseID: "toolu_abc123",
		Content:   json.RawMessage(`"The weather is sunny"`),
		IsError:   &isError,
	}

	// Marshal
	data, err := json.Marshal(block)
	if err != nil {
		t.Errorf("Failed to marshal tool_result block: %v", err)
		return
	}

	// Unmarshal
	var block2 ContentBlock
	err = json.Unmarshal(data, &block2)
	if err != nil {
		t.Errorf("Failed to unmarshal tool_result block: %v", err)
		return
	}

	if block2.Type != "tool_result" {
		t.Errorf("Type mismatch: got %q", block2.Type)
	}
	if block2.ToolUseID != "toolu_abc123" {
		t.Errorf("ToolUseID mismatch: got %q", block2.ToolUseID)
	}
	if string(block2.Content) != `"The weather is sunny"` {
		t.Errorf("Content mismatch: got %s", block2.Content)
	}
	if block2.IsError == nil || *block2.IsError != true {
		t.Errorf("IsError mismatch")
	}
}

// TestContentBlock_ThinkingBlock tests marshal/unmarshal a thinking block.
func TestContentBlock_ThinkingBlock(t *testing.T) {
	block := ContentBlock{
		Type:      "thinking",
		Thinking:  "Let me think about this step by step...",
		Signature: "sig_abc123",
	}

	// Marshal
	data, err := json.Marshal(block)
	if err != nil {
		t.Errorf("Failed to marshal thinking block: %v", err)
		return
	}

	// Unmarshal
	var block2 ContentBlock
	err = json.Unmarshal(data, &block2)
	if err != nil {
		t.Errorf("Failed to unmarshal thinking block: %v", err)
		return
	}

	if block2.Type != "thinking" {
		t.Errorf("Type mismatch: got %q", block2.Type)
	}
	if block2.Thinking != "Let me think about this step by step..." {
		t.Errorf("Thinking mismatch: got %q", block2.Thinking)
	}
	if block2.Signature != "sig_abc123" {
		t.Errorf("Signature mismatch: got %q", block2.Signature)
	}
}

// TestContentBlock_RedactedThinkingBlock tests marshal/unmarshal a redacted_thinking block.
func TestContentBlock_RedactedThinkingBlock(t *testing.T) {
	block := ContentBlock{
		Type: "redacted_thinking",
		Data: "redacted_data_here",
	}

	// Marshal
	data, err := json.Marshal(block)
	if err != nil {
		t.Errorf("Failed to marshal redacted_thinking block: %v", err)
		return
	}

	// Unmarshal
	var block2 ContentBlock
	err = json.Unmarshal(data, &block2)
	if err != nil {
		t.Errorf("Failed to unmarshal redacted_thinking block: %v", err)
		return
	}

	if block2.Type != "redacted_thinking" {
		t.Errorf("Type mismatch: got %q", block2.Type)
	}
	if block2.Data != "redacted_data_here" {
		t.Errorf("Data mismatch: got %q", block2.Data)
	}
}

// TestContentBlock_ImageBlock tests marshal/unmarshal an image block.
func TestContentBlock_ImageBlock(t *testing.T) {
	block := ContentBlock{
		Type: "image",
		Source: &ImageSource{
			Type:      "base64",
			MediaType: "image/jpeg",
			Data:      "iVBORw0KGgo=",
		},
	}

	// Marshal
	data, err := json.Marshal(block)
	if err != nil {
		t.Errorf("Failed to marshal image block: %v", err)
		return
	}

	// Verify nested source
	var raw map[string]interface{}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	source := raw["source"].(map[string]interface{})
	if source["type"] != "base64" {
		t.Errorf("source.type mismatch")
	}
	if source["media_type"] != "image/jpeg" {
		t.Errorf("source.media_type mismatch")
	}

	// Unmarshal
	var block2 ContentBlock
	err = json.Unmarshal(data, &block2)
	if err != nil {
		t.Errorf("Failed to unmarshal image block: %v", err)
		return
	}

	if block2.Type != "image" {
		t.Errorf("Type mismatch: got %q", block2.Type)
	}
	if block2.Source == nil {
		t.Errorf("Source is nil")
	} else {
		if block2.Source.Type != "base64" {
			t.Errorf("Source.Type mismatch: got %q", block2.Source.Type)
		}
		if block2.Source.MediaType != "image/jpeg" {
			t.Errorf("Source.MediaType mismatch: got %q", block2.Source.MediaType)
		}
		if block2.Source.Data != "iVBORw0KGgo=" {
			t.Errorf("Source.Data mismatch: got %q", block2.Source.Data)
		}
	}
}

// TestContentBlock_WithCacheControl tests cache_control field serialization.
func TestContentBlock_WithCacheControl(t *testing.T) {
	block := ContentBlock{
		Type:         "text",
		Text:         "This has cache control",
		CacheControl: &CacheControl{Type: "ephemeral"},
	}

	// Marshal
	data, err := json.Marshal(block)
	if err != nil {
		t.Errorf("Failed to marshal content block with cache_control: %v", err)
		return
	}

	// Verify cache_control is present
	var raw map[string]interface{}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	cc := raw["cache_control"]
	if cc == nil {
		t.Errorf("cache_control should be present")
		return
	}
	ccMap := cc.(map[string]interface{})
	if ccMap["type"] != "ephemeral" {
		t.Errorf("cache_control.type mismatch: got %v", ccMap["type"])
	}

	// Unmarshal
	var block2 ContentBlock
	err = json.Unmarshal(data, &block2)
	if err != nil {
		t.Errorf("Failed to unmarshal: %v", err)
		return
	}

	if block2.CacheControl == nil {
		t.Errorf("CacheControl is nil")
	} else if block2.CacheControl.Type != "ephemeral" {
		t.Errorf("CacheControl.Type mismatch: got %q", block2.CacheControl.Type)
	}

	// Test without cache_control (should be omitted)
	blockNoCache := ContentBlock{Type: "text", Text: "No cache"}
	dataNoCache, _ := json.Marshal(blockNoCache)
	var rawNoCache map[string]interface{}
	if err := json.Unmarshal(dataNoCache, &rawNoCache); err != nil {
		t.Fatal(err)
	}
	if rawNoCache["cache_control"] != nil {
		t.Errorf("cache_control should be omitted when nil")
	}
}

// TestMessagesResponse_MarshalJSON tests full response marshaling.
func TestMessagesResponse_MarshalJSON(t *testing.T) {
	resp := MessagesResponse{
		ID:    "msg_abc123",
		Type:  "message",
		Role:  "assistant",
		Model: "claude-3-5-sonnet-20241022",
		Content: []ContentBlock{
			{Type: "text", Text: "Hello!"},
			{Type: "tool_use", ID: "toolu_1", Name: "test", Input: json.RawMessage(`{}`)},
		},
		StopReason: stringPtr("end_turn"),
		Usage: Usage{
			InputTokens:              100,
			OutputTokens:             50,
			CacheCreationInputTokens: 200,
			CacheReadInputTokens:     150,
		},
	}

	// Marshal
	data, err := json.Marshal(resp)
	if err != nil {
		t.Errorf("Failed to marshal MessagesResponse: %v", err)
		return
	}

	// Unmarshal
	var resp2 MessagesResponse
	err = json.Unmarshal(data, &resp2)
	if err != nil {
		t.Errorf("Failed to unmarshal MessagesResponse: %v", err)
		return
	}

	// Verify
	if resp2.ID != "msg_abc123" {
		t.Errorf("ID mismatch")
	}
	if resp2.Type != "message" {
		t.Errorf("Type mismatch")
	}
	if resp2.Role != "assistant" {
		t.Errorf("Role mismatch")
	}
	if resp2.Model != "claude-3-5-sonnet-20241022" {
		t.Errorf("Model mismatch")
	}
	if len(resp2.Content) != 2 {
		t.Errorf("Content length: got %d", len(resp2.Content))
	}
	if resp2.Content[0].Type != "text" || resp2.Content[0].Text != "Hello!" {
		t.Errorf("Content[0] mismatch")
	}
	if resp2.Content[1].Type != "tool_use" || resp2.Content[1].ID != "toolu_1" {
		t.Errorf("Content[1] mismatch")
	}
	if resp2.Usage.InputTokens != 100 {
		t.Errorf("Usage.InputTokens mismatch")
	}
	if resp2.Usage.OutputTokens != 50 {
		t.Errorf("Usage.OutputTokens mismatch")
	}
	if resp2.Usage.CacheCreationInputTokens != 200 {
		t.Errorf("Usage.CacheCreationInputTokens mismatch")
	}
	if resp2.Usage.CacheReadInputTokens != 150 {
		t.Errorf("Usage.CacheReadInputTokens mismatch")
	}
}

// TestUsage_CacheTokens tests that cache tokens serialize with omitempty.
func TestUsage_CacheTokens(t *testing.T) {
	// Test with zero values - should be omitted
	usageZero := Usage{
		InputTokens:  10,
		OutputTokens: 20,
	}
	dataZero, err := json.Marshal(usageZero)
	if err != nil {
		t.Errorf("Failed to marshal zero usage: %v", err)
		return
	}

	var rawZero map[string]interface{}
	if err := json.Unmarshal(dataZero, &rawZero); err != nil {
		t.Fatal(err)
	}
	if rawZero["cache_creation_input_tokens"] != nil {
		t.Errorf("cache_creation_input_tokens should be omitted when zero")
	}
	if rawZero["cache_read_input_tokens"] != nil {
		t.Errorf("cache_read_input_tokens should be omitted when zero")
	}

	// Test with non-zero values - should be present
	usageNonZero := Usage{
		InputTokens:              10,
		OutputTokens:             20,
		CacheCreationInputTokens: 100,
		CacheReadInputTokens:     50,
	}
	dataNonZero, err := json.Marshal(usageNonZero)
	if err != nil {
		t.Errorf("Failed to marshal non-zero usage: %v", err)
		return
	}

	var rawNonZero map[string]interface{}
	if err := json.Unmarshal(dataNonZero, &rawNonZero); err != nil {
		t.Fatal(err)
	}
	if rawNonZero["cache_creation_input_tokens"] == nil {
		t.Errorf("cache_creation_input_tokens should be present when non-zero")
	}
	if rawNonZero["cache_read_input_tokens"] == nil {
		t.Errorf("cache_read_input_tokens should be present when non-zero")
	}
	if rawNonZero["cache_creation_input_tokens"].(float64) != 100 {
		t.Errorf("cache_creation_input_tokens value mismatch")
	}
	if rawNonZero["cache_read_input_tokens"].(float64) != 50 {
		t.Errorf("cache_read_input_tokens value mismatch")
	}
}

// TestMessage_StringContent tests Message with string content.
func TestMessage_StringContent(t *testing.T) {
	msg := Message{
		Role:    "user",
		Content: json.RawMessage(`"Hello, world!"`),
	}

	// Marshal
	data, err := json.Marshal(msg)
	if err != nil {
		t.Errorf("Failed to marshal message with string content: %v", err)
		return
	}

	// Unmarshal
	var msg2 Message
	err = json.Unmarshal(data, &msg2)
	if err != nil {
		t.Errorf("Failed to unmarshal message: %v", err)
		return
	}

	if msg2.Role != "user" {
		t.Errorf("Role mismatch: got %q", msg2.Role)
	}
	if string(msg2.Content) != `"Hello, world!"` {
		t.Errorf("Content mismatch: got %s", msg2.Content)
	}

	// Also test unmarshaling from JSON string
	jsonStr := `{"role": "assistant", "content": "Hi there!"}`
	var msg3 Message
	if err := json.Unmarshal([]byte(jsonStr), &msg3); err != nil {
		t.Fatal(err)
	}
	if msg3.Role != "assistant" {
		t.Errorf("Role unmarshal mismatch")
	}
	if string(msg3.Content) != `"Hi there!"` {
		t.Errorf("Content unmarshal mismatch")
	}
}

// TestMessage_ArrayContent tests Message with array content.
func TestMessage_ArrayContent(t *testing.T) {
	msg := Message{
		Role: "assistant",
		Content: json.RawMessage(`[
			{"type": "text", "text": "Hello"},
			{"type": "text", "text": "World"}
		]`),
	}

	// Marshal
	data, err := json.Marshal(msg)
	if err != nil {
		t.Errorf("Failed to marshal message with array content: %v", err)
		return
	}

	// Unmarshal
	var msg2 Message
	err = json.Unmarshal(data, &msg2)
	if err != nil {
		t.Errorf("Failed to unmarshal message: %v", err)
		return
	}

	if msg2.Role != "assistant" {
		t.Errorf("Role mismatch")
	}

	// Parse the content as array to verify
	var contentArr []ContentBlock
	err = json.Unmarshal(msg2.Content, &contentArr)
	if err != nil {
		t.Errorf("Failed to parse content as array: %v", err)
		return
	}
	if len(contentArr) != 2 {
		t.Errorf("Content array length: got %d", len(contentArr))
	}
	if contentArr[0].Text != "Hello" || contentArr[1].Text != "World" {
		t.Errorf("Content text mismatch")
	}
}

// TestSystemBlock_WithCacheControl tests SystemBlock serialization with/without cache_control.
func TestSystemBlock_WithCacheControl(t *testing.T) {
	// With cache_control
	sysWithCache := SystemBlock{
		Type:         "text",
		Text:         "System prompt with caching",
		CacheControl: &CacheControl{Type: "ephemeral"},
	}

	dataWithCache, err := json.Marshal(sysWithCache)
	if err != nil {
		t.Errorf("Failed to marshal system block with cache_control: %v", err)
		return
	}

	var rawWith map[string]interface{}
	if err := json.Unmarshal(dataWithCache, &rawWith); err != nil {
		t.Fatal(err)
	}
	cc := rawWith["cache_control"].(map[string]interface{})
	if cc["type"] != "ephemeral" {
		t.Errorf("cache_control.type mismatch")
	}

	// Unmarshal
	var sysWithCache2 SystemBlock
	if err := json.Unmarshal(dataWithCache, &sysWithCache2); err != nil {
		t.Fatal(err)
	}
	if sysWithCache2.CacheControl == nil || sysWithCache2.CacheControl.Type != "ephemeral" {
		t.Errorf("Unmarshal cache_control failed")
	}

	// Without cache_control
	sysNoCache := SystemBlock{
		Type: "text",
		Text: "System prompt without caching",
	}
	dataNoCache, _ := json.Marshal(sysNoCache)
	var rawNoCache map[string]interface{}
	if err := json.Unmarshal(dataNoCache, &rawNoCache); err != nil {
		t.Fatal(err)
	}
	if rawNoCache["cache_control"] != nil {
		t.Errorf("cache_control should be omitted")
	}
}

// TestToolChoice_DisableParallelToolUse tests ToolChoice with DisableParallelToolUse.
func TestToolChoice_DisableParallelToolUse(t *testing.T) {
	// Note: The actual ToolChoice type doesn't have DisableParallelToolUse field
	// This test verifies the current implementation
	tc := ToolChoice{
		Type: "tool",
		Name: "my_tool",
	}

	data, err := json.Marshal(tc)
	if err != nil {
		t.Errorf("Failed to marshal ToolChoice: %v", err)
		return
	}

	var tc2 ToolChoice
	err = json.Unmarshal(data, &tc2)
	if err != nil {
		t.Errorf("Failed to unmarshal ToolChoice: %v", err)
		return
	}

	if tc2.Type != "tool" {
		t.Errorf("Type mismatch")
	}
	if tc2.Name != "my_tool" {
		t.Errorf("Name mismatch")
	}

	// Test auto type
	tcAuto := ToolChoice{Type: "auto"}
	dataAuto, _ := json.Marshal(tcAuto)
	var tcAuto2 ToolChoice
	if err := json.Unmarshal(dataAuto, &tcAuto2); err != nil {
		t.Fatal(err)
	}
	if tcAuto2.Type != "auto" || tcAuto2.Name != "" {
		t.Errorf("Auto ToolChoice mismatch")
	}
}

// TestErrorResponse_MarshalJSON tests ErrorResponse marshaling.
func TestErrorResponse_MarshalJSON(t *testing.T) {
	errResp := ErrorResponse{
		Type: "error",
		Error: ErrorDetail{
			Type:    "invalid_request_error",
			Message: "Missing required field 'model'",
		},
	}

	// Marshal
	data, err := json.Marshal(errResp)
	if err != nil {
		t.Errorf("Failed to marshal ErrorResponse: %v", err)
		return
	}

	// Verify JSON structure
	var raw map[string]interface{}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if raw["type"] != "error" {
		t.Errorf("type mismatch")
	}
	errObj := raw["error"].(map[string]interface{})
	if errObj["type"] != "invalid_request_error" {
		t.Errorf("error.type mismatch")
	}
	if errObj["message"] != "Missing required field 'model'" {
		t.Errorf("error.message mismatch")
	}

	// Unmarshal
	var errResp2 ErrorResponse
	err = json.Unmarshal(data, &errResp2)
	if err != nil {
		t.Errorf("Failed to unmarshal ErrorResponse: %v", err)
		return
	}

	if errResp2.Type != "error" {
		t.Errorf("Type mismatch")
	}
	if errResp2.Error.Type != "invalid_request_error" {
		t.Errorf("Error.Type mismatch")
	}
	if errResp2.Error.Message != "Missing required field 'model'" {
		t.Errorf("Error.Message mismatch")
	}

	// Test unmarshaling from JSON string
	jsonStr := `{"type": "error", "error": {"type": "rate_limit_error", "message": "Rate limit exceeded"}}`
	var errResp3 ErrorResponse
	if err := json.Unmarshal([]byte(jsonStr), &errResp3); err != nil {
		t.Fatal(err)
	}
	if errResp3.Error.Type != "rate_limit_error" {
		t.Errorf("Unmarshal error type failed")
	}
	if errResp3.Error.Message != "Rate limit exceeded" {
		t.Errorf("Unmarshal error message failed")
	}
}
