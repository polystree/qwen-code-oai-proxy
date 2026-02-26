package anthropic

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// makeSSELine creates an SSE data line with the given JSON content.
func makeSSELine(data string) string {
	return "data: " + data + "\n\n"
}

// makeChunk creates an OpenAI streaming chunk JSON string.
func makeChunk(id, model string, delta streamDelta, finishReason string, usage *struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
},
) string {
	chunk := struct {
		ID      string `json:"id"`
		Model   string `json:"model"`
		Choices []struct {
			Index        int         `json:"index"`
			Delta        streamDelta `json:"delta"`
			FinishReason string      `json:"finish_reason"`
		} `json:"choices"`
		Usage *struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}{
		ID:    id,
		Model: model,
		Choices: []struct {
			Index        int         `json:"index"`
			Delta        streamDelta `json:"delta"`
			FinishReason string      `json:"finish_reason"`
		}{
			{
				Index:        0,
				Delta:        delta,
				FinishReason: finishReason,
			},
		},
		Usage: usage,
	}
	b, _ := json.Marshal(chunk)
	return string(b)
}

// parseSSEEvents parses the SSE output and returns a slice of event type and data pairs.
func parseSSEEvents(output string) []struct {
	Event string
	Data  string
} {
	var events []struct {
		Event string
		Data  string
	}
	parts := strings.Split(output, "\n\n")
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		lines := strings.Split(part, "\n")
		var ev struct {
			Event string
			Data  string
		}
		for _, line := range lines {
			if strings.HasPrefix(line, "event: ") {
				ev.Event = strings.TrimPrefix(line, "event: ")
			} else if strings.HasPrefix(line, "data: ") {
				ev.Data = strings.TrimPrefix(line, "data: ")
			}
		}
		if ev.Event != "" || ev.Data != "" {
			events = append(events, ev)
		}
	}
	return events
}

// TestStreamTranslator_BasicTextStream tests a simple text delta stream.
func TestStreamTranslator_BasicTextStream(t *testing.T) {
	var buf bytes.Buffer
	st := NewStreamTranslator(&buf, "claude-3-5-sonnet-20241022", "msg_123")

	// Build input: role delta, content deltas, finish_reason "stop", [DONE]
	input := ""

	// First chunk: role delta
	input += makeSSELine(makeChunk("chatcmpl-123", "gpt-4", streamDelta{Role: "assistant"}, "", nil))

	// Second chunk: content "Hello"
	input += makeSSELine(makeChunk("chatcmpl-123", "gpt-4", streamDelta{Content: "Hello"}, "", nil))

	// Third chunk: content " world"
	input += makeSSELine(makeChunk("chatcmpl-123", "gpt-4", streamDelta{Content: " world"}, "", nil))

	// Fourth chunk: finish_reason "stop"
	input += makeSSELine(makeChunk("chatcmpl-123", "gpt-4", streamDelta{}, "stop", nil))

	// [DONE]
	input += makeSSELine("[DONE]")

	// Write all input
	_, err := st.Write([]byte(input))
	if err != nil {
		t.Fatalf("Write error: %v", err)
	}

	output := buf.String()
	events := parseSSEEvents(output)

	// Expected sequence: ping, message_start, content_block_start(text), content_block_delta("Hello"), content_block_delta(" world"), content_block_stop, message_delta(end_turn), message_stop
	expectedEvents := []string{"ping", "message_start", "content_block_start", "content_block_delta", "content_block_delta", "content_block_stop", "message_delta", "message_stop"}

	if len(events) != len(expectedEvents) {
		t.Errorf("Expected %d events, got %d", len(expectedEvents), len(events))
		t.Logf("Output: %s", output)
		return
	}

	for i, expected := range expectedEvents {
		if events[i].Event != expected {
			t.Errorf("Event %d: expected %s, got %s", i, expected, events[i].Event)
		}
	}

	// Verify content_block_delta contains "Hello" and " world"
	foundHello := false
	foundWorld := false
	for _, ev := range events {
		if ev.Event == "content_block_delta" {
			if strings.Contains(ev.Data, "Hello") {
				foundHello = true
			}
			if strings.Contains(ev.Data, "world") {
				foundWorld = true
			}
		}
	}
	if !foundHello {
		t.Error("Missing 'Hello' in content_block_delta")
	}
	if !foundWorld {
		t.Error("Missing 'world' in content_block_delta")
	}

	// Verify message_delta has end_turn
	for _, ev := range events {
		if ev.Event == "message_delta" {
			if !strings.Contains(ev.Data, "end_turn") {
				t.Errorf("message_delta should contain end_turn, got: %s", ev.Data)
			}
		}
	}
}

// TestStreamTranslator_ThinkingAndText tests reasoning then text stream.
func TestStreamTranslator_ThinkingAndText(t *testing.T) {
	var buf bytes.Buffer
	st := NewStreamTranslator(&buf, "claude-3-5-sonnet-20241022", "msg_123")

	input := ""

	// First chunk: reasoning_content "Let me think"
	input += makeSSELine(makeChunk("chatcmpl-123", "gpt-4", streamDelta{ReasoningContent: "Let me think"}, "", nil))

	// Second chunk: reasoning_content "..."
	input += makeSSELine(makeChunk("chatcmpl-123", "gpt-4", streamDelta{ReasoningContent: "..."}, "", nil))

	// Third chunk: content "Answer"
	input += makeSSELine(makeChunk("chatcmpl-123", "gpt-4", streamDelta{Content: "Answer"}, "", nil))

	// Fourth chunk: finish_reason "stop"
	input += makeSSELine(makeChunk("chatcmpl-123", "gpt-4", streamDelta{}, "stop", nil))

	// [DONE]
	input += makeSSELine("[DONE]")

	_, err := st.Write([]byte(input))
	if err != nil {
		t.Fatalf("Write error: %v", err)
	}

	output := buf.String()
	events := parseSSEEvents(output)

	//nolint:dupword // Intentional: describes sequential SSE event names
	// Expected: ping, message_start, content_block_start(thinking), thinking_delta, thinking_delta, signature_delta, content_block_stop, content_block_start(text), text_delta, content_block_stop, message_delta(end_turn), message_stop
	expectedEvents := []string{
		"ping", "message_start",
		"content_block_start", "content_block_delta", "content_block_delta", "content_block_delta", "content_block_stop",
		"content_block_start", "content_block_delta", "content_block_stop",
		"message_delta", "message_stop",
	}

	if len(events) != len(expectedEvents) {
		t.Errorf("Expected %d events, got %d", len(expectedEvents), len(events))
		t.Logf("Output: %s", output)
		return
	}

	for i, expected := range expectedEvents {
		if events[i].Event != expected {
			t.Errorf("Event %d: expected %s, got %s", i, expected, events[i].Event)
		}
	}

	// Verify thinking block comes first
	foundThinkingBlock := false
	foundTextBlock := false
	for i, ev := range events {
		if ev.Event == "content_block_start" {
			if strings.Contains(ev.Data, "thinking") {
				foundThinkingBlock = true
				// Next content_block_delta should have thinking_delta
				if i+1 < len(events) && events[i+1].Event == "content_block_delta" {
					if !strings.Contains(events[i+1].Data, "thinking_delta") {
						t.Errorf("Expected thinking_delta after thinking block start")
					}
				}
			}
			if strings.Contains(ev.Data, "\"type\":\"text\"") {
				foundTextBlock = true
			}
		}
	}
	if !foundThinkingBlock {
		t.Error("Missing thinking block")
	}
	if !foundTextBlock {
		t.Error("Missing text block")
	}
}

// TestStreamTranslator_ToolUseStream tests tool call streaming.
func TestStreamTranslator_ToolUseStream(t *testing.T) {
	var buf bytes.Buffer
	st := NewStreamTranslator(&buf, "claude-3-5-sonnet-20241022", "msg_123")

	input := ""

	// First chunk: content "I'll check"
	input += makeSSELine(makeChunk("chatcmpl-123", "gpt-4", streamDelta{Content: "I'll check"}, "", nil))

	// Second chunk: tool_call with id and name
	input += makeSSELine(makeChunk("chatcmpl-123", "gpt-4", streamDelta{
		ToolCalls: []streamToolCall{
			{Index: 0, ID: "call_123", Type: "function", Function: struct {
				Name      string `json:"name,omitempty"`
				Arguments string `json:"arguments,omitempty"`
			}{Name: "get_weather"}},
		},
	}, "", nil))

	// Third chunk: tool_call arguments partial 1
	input += makeSSELine(makeChunk("chatcmpl-123", "gpt-4", streamDelta{
		ToolCalls: []streamToolCall{
			{Index: 0, Function: struct {
				Name      string `json:"name,omitempty"`
				Arguments string `json:"arguments,omitempty"`
			}{Arguments: "{\"lo"}},
		},
	}, "", nil))

	// Fourth chunk: tool_call arguments partial 2
	input += makeSSELine(makeChunk("chatcmpl-123", "gpt-4", streamDelta{
		ToolCalls: []streamToolCall{
			{Index: 0, Function: struct {
				Name      string `json:"name,omitempty"`
				Arguments string `json:"arguments,omitempty"`
			}{Arguments: "cation\":\"NY\"}"}},
		},
	}, "", nil))

	// Fifth chunk: finish_reason "tool_calls"
	input += makeSSELine(makeChunk("chatcmpl-123", "gpt-4", streamDelta{}, "tool_calls", nil))

	// [DONE]
	input += makeSSELine("[DONE]")

	_, err := st.Write([]byte(input))
	if err != nil {
		t.Fatalf("Write error: %v", err)
	}

	output := buf.String()
	events := parseSSEEvents(output)

	//nolint:dupword // Intentional: describes sequential SSE event names
	// Expected: ping, message_start, content_block_start(text), text_delta, content_block_stop, content_block_start(tool_use), input_json_delta, input_json_delta, content_block_stop, message_delta(tool_use), message_stop
	expectedEvents := []string{
		"ping", "message_start",
		"content_block_start", "content_block_delta", "content_block_stop",
		"content_block_start", "content_block_delta", "content_block_delta", "content_block_stop",
		"message_delta", "message_stop",
	}

	if len(events) != len(expectedEvents) {
		t.Errorf("Expected %d events, got %d", len(expectedEvents), len(events))
		t.Logf("Output: %s", output)
		return
	}

	for i, expected := range expectedEvents {
		if events[i].Event != expected {
			t.Errorf("Event %d: expected %s, got %s (data: %s)", i, expected, events[i].Event, events[i].Data)
		}
	}

	// Verify tool_use block has correct id and name
	foundToolUse := false
	for _, ev := range events {
		if ev.Event == "content_block_start" && strings.Contains(ev.Data, "tool_use") {
			if !strings.Contains(ev.Data, "call_123") {
				t.Errorf("tool_use block should have id call_123, got: %s", ev.Data)
			}
			if !strings.Contains(ev.Data, "get_weather") {
				t.Errorf("tool_use block should have name get_weather, got: %s", ev.Data)
			}
			foundToolUse = true
		}
	}
	if !foundToolUse {
		t.Error("Missing tool_use block")
	}

	// Verify input_json_delta
	foundInputJSON := false
	for _, ev := range events {
		if ev.Event == "content_block_delta" && strings.Contains(ev.Data, "input_json_delta") {
			foundInputJSON = true
		}
	}
	if !foundInputJSON {
		t.Error("Missing input_json_delta in content_block_delta")
	}

	// Verify message_delta has tool_use
	for _, ev := range events {
		if ev.Event == "message_delta" {
			if !strings.Contains(ev.Data, "tool_use") {
				t.Errorf("message_delta should contain tool_use, got: %s", ev.Data)
			}
		}
	}
}

// TestStreamTranslator_FinishReasonMapping tests all finish reason mappings.
func TestStreamTranslator_FinishReasonMapping(t *testing.T) {
	tests := []struct {
		openaiReason    string
		anthropicReason string
	}{
		{"stop", "end_turn"},
		{"tool_calls", "tool_use"},
		{"length", "max_tokens"},
	}

	for _, tt := range tests {
		t.Run(tt.openaiReason, func(t *testing.T) {
			result := mapFinishReason(tt.openaiReason)
			if result != tt.anthropicReason {
				t.Errorf("mapFinishReason(%s) = %s, want %s", tt.openaiReason, result, tt.anthropicReason)
			}
		})
	}
}

// TestStreamTranslator_UsageOnlyChunk tests final usage chunk with empty choices.
func TestStreamTranslator_UsageOnlyChunk(t *testing.T) {
	var buf bytes.Buffer
	st := NewStreamTranslator(&buf, "claude-3-5-sonnet-20241022", "msg_123")

	input := ""

	// First chunk: content delta
	input += makeSSELine(makeChunk("chatcmpl-123", "gpt-4", streamDelta{Content: "Hello"}, "", nil))

	// Second chunk: usage-only chunk with empty choices
	usageChunk := `{"id":"chatcmpl-123","model":"gpt-4","choices":[],"usage":{"prompt_tokens":10,"completion_tokens":20}}`
	input += makeSSELine(usageChunk)

	// Third chunk: finish_reason "stop"
	input += makeSSELine(makeChunk("chatcmpl-123", "gpt-4", streamDelta{}, "stop", nil))

	// [DONE]
	input += makeSSELine("[DONE]")

	_, err := st.Write([]byte(input))
	if err != nil {
		t.Fatalf("Write error: %v", err)
	}

	output := buf.String()
	events := parseSSEEvents(output)

	// Find message_delta and verify output_tokens
	foundMessageDelta := false
	for _, ev := range events {
		if ev.Event == "message_delta" {
			foundMessageDelta = true
			if !strings.Contains(ev.Data, "20") {
				t.Errorf("message_delta should contain output_tokens: 20, got: %s", ev.Data)
			}
		}
	}
	if !foundMessageDelta {
		t.Error("Missing message_delta event")
		t.Logf("Output: %s", output)
	}
}

// TestStreamTranslator_PingEvent tests that ping is sent before message_start.
func TestStreamTranslator_PingEvent(t *testing.T) {
	var buf bytes.Buffer
	st := NewStreamTranslator(&buf, "claude-3-5-sonnet-20241022", "msg_123")

	input := ""
	// Just role delta
	input += makeSSELine(makeChunk("chatcmpl-123", "gpt-4", streamDelta{Role: "assistant"}, "", nil))

	// Also send finish to complete the stream
	input += makeSSELine(makeChunk("chatcmpl-123", "gpt-4", streamDelta{}, "stop", nil))
	input += makeSSELine("[DONE]")

	_, err := st.Write([]byte(input))
	if err != nil {
		t.Fatalf("Write error: %v", err)
	}

	output := buf.String()
	events := parseSSEEvents(output)

	if len(events) < 2 {
		t.Fatalf("Expected at least 2 events, got %d", len(events))
		t.Logf("Output: %s", output)
	}

	// First event should be ping
	if events[0].Event != "ping" {
		t.Errorf("First event should be ping, got %s", events[0].Event)
	}

	// Second event should be message_start
	if events[1].Event != "message_start" {
		t.Errorf("Second event should be message_start, got %s", events[1].Event)
	}
}

// TestStreamTranslator_HandleDoneIdempotent tests that [DONE] after finish_reason doesn't send duplicates.
func TestStreamTranslator_HandleDoneIdempotent(t *testing.T) {
	var buf bytes.Buffer
	st := NewStreamTranslator(&buf, "claude-3-5-sonnet-20241022", "msg_123")

	input := ""

	// First chunk: content delta
	input += makeSSELine(makeChunk("chatcmpl-123", "gpt-4", streamDelta{Content: "Hello"}, "", nil))

	// Second chunk: finish_reason "stop" (this triggers handleFinish)
	input += makeSSELine(makeChunk("chatcmpl-123", "gpt-4", streamDelta{}, "stop", nil))

	// [DONE] - should be idempotent
	input += makeSSELine("[DONE]")

	// Another [DONE] - still should be idempotent
	input += makeSSELine("[DONE]")

	_, err := st.Write([]byte(input))
	if err != nil {
		t.Fatalf("Write error: %v", err)
	}

	output := buf.String()
	events := parseSSEEvents(output)

	// Count message_delta and message_stop events
	messageDeltaCount := 0
	messageStopCount := 0
	for _, ev := range events {
		if ev.Event == "message_delta" {
			messageDeltaCount++
		}
		if ev.Event == "message_stop" {
			messageStopCount++
		}
	}

	if messageDeltaCount != 1 {
		t.Errorf("Expected 1 message_delta, got %d", messageDeltaCount)
	}
	if messageStopCount != 1 {
		t.Errorf("Expected 1 message_stop, got %d", messageStopCount)
	}

	// Verify there are no duplicate events after the first finish
	t.Logf("Total events: %d", len(events))
	for i, ev := range events {
		t.Logf("Event %d: %s", i, ev.Event)
	}
}

// TestStreamTranslator_PartialLines tests writing partial lines in multiple Write() calls.
func TestStreamTranslator_PartialLines(t *testing.T) {
	var buf bytes.Buffer
	st := NewStreamTranslator(&buf, "claude-3-5-sonnet-20241022", "msg_123")

	// First Write: partial line (no newline yet)
	_, err := st.Write([]byte("data: "))
	if err != nil {
		t.Fatalf("Write error: %v", err)
	}

	// Second Write: complete the chunk JSON
	chunk := makeChunk("chatcmpl-123", "gpt-4", streamDelta{Content: "Hello"}, "", nil)
	_, err = st.Write([]byte(chunk + "\n\n"))
	if err != nil {
		t.Fatalf("Write error: %v", err)
	}

	// Third Write: more content
	_, err = st.Write([]byte(makeSSELine(makeChunk("chatcmpl-123", "gpt-4", streamDelta{Content: " world"}, "stop", nil))))
	if err != nil {
		t.Fatalf("Write error: %v", err)
	}

	// Fourth Write: [DONE]
	_, err = st.Write([]byte(makeSSELine("[DONE]")))
	if err != nil {
		t.Fatalf("Write error: %v", err)
	}

	output := buf.String()
	events := parseSSEEvents(output)

	//nolint:dupword // Intentional: describes sequential SSE event names
	// Should have: ping, message_start, content_block_start, content_block_delta, content_block_delta, content_block_stop, message_delta, message_stop
	expectedMinEvents := 6 // At minimum we should have message_start, content blocks, message_delta, message_stop

	if len(events) < expectedMinEvents {
		t.Errorf("Expected at least %d events, got %d", expectedMinEvents, len(events))
		t.Logf("Output: %s", output)
		return
	}

	// Verify we got content_block_delta with "Hello"
	foundHello := false
	for _, ev := range events {
		if ev.Event == "content_block_delta" && strings.Contains(ev.Data, "Hello") {
			foundHello = true
		}
	}
	if !foundHello {
		t.Error("Did not find 'Hello' in content_block_delta - buffering may not be working")
	}

	// Verify message_delta has end_turn
	foundEndTurn := false
	for _, ev := range events {
		if ev.Event == "message_delta" && strings.Contains(ev.Data, "end_turn") {
			foundEndTurn = true
		}
	}
	if !foundEndTurn {
		t.Error("Did not find end_turn in message_delta")
	}
}
