package anthropic

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// Finish reason constants for mapping OpenAI to Anthropic.
const (
	finishReasonEndTurn   = "end_turn"
	finishReasonStop      = "stop"
	finishReasonToolCalls = "tool_calls"
	finishReasonLength    = "length"
	finishReasonMaxTokens = "max_tokens"
)

// StreamTranslator translates OpenAI SSE chunks to Anthropic Messages API streaming events.
type StreamTranslator struct {
	w            io.Writer
	model        string
	msgID        string
	started      bool   // has message_start been sent?
	finished     bool   // has handleFinish been called?
	blockIndex   int    // current content block index
	blockOpen    bool   // is a content block currently open?
	blockType    string // current block type ("text", "tool_use", or "thinking")
	inputTokens  int    // from first chunk's usage or estimated
	outputTokens int    // from final usage chunk
	buf          bytes.Buffer
}

// NewStreamTranslator creates a new StreamTranslator.
func NewStreamTranslator(w io.Writer, model, msgID string) *StreamTranslator {
	return &StreamTranslator{
		w:     w,
		model: model,
		msgID: msgID,
	}
}

// streamChunk represents an incoming OpenAI streaming chunk.
type streamChunk struct {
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
}

// streamDelta represents the delta in an OpenAI streaming chunk.
type streamDelta struct {
	Role             string           `json:"role,omitempty"`
	Content          string           `json:"content,omitempty"`
	ReasoningContent string           `json:"reasoning_content,omitempty"`
	ToolCalls        []streamToolCall `json:"tool_calls,omitempty"`
}

// streamToolCall represents a tool call in an OpenAI streaming chunk.
type streamToolCall struct {
	Index    int    `json:"index"`
	ID       string `json:"id,omitempty"`
	Type     string `json:"type,omitempty"`
	Function struct {
		Name      string `json:"name,omitempty"`
		Arguments string `json:"arguments,omitempty"`
	} `json:"function"`
}

// Write implements io.Writer - translates OpenAI SSE to Anthropic streaming events.
func (st *StreamTranslator) Write(p []byte) (n int, err error) {
	// Append to internal buffer
	st.buf.Write(p)

	// Process complete lines (ending in '\n')
	var lines []string
	for {
		line, err := st.buf.ReadString('\n')
		if err != nil {
			// No complete line yet, put back the remainder
			if errors.Is(err, io.EOF) {
				st.buf.WriteString(line)
				break
			}
			return n, err
		}

		// Remove the trailing newline
		line = line[:len(line)-1]
		if line != "" {
			lines = append(lines, line)
		}
	}

	// Process each line
	for _, line := range lines {
		if err := st.processLine(line); err != nil {
			return n, err
		}
	}

	return len(p), nil
}

// processLine processes a single SSE line.
//
//nolint:gocognit,gocyclo // High complexity is inherent to the multi-event SSE protocol translation.
func (st *StreamTranslator) processLine(line string) error {
	// Skip empty lines
	if line == "" {
		return nil
	}

	// Strip "data: " prefix
	if len(line) < 6 || line[:6] != "data: " {
		return nil // Skip non-data lines
	}
	data := line[6:]

	// Handle [DONE]
	if data == "[DONE]" {
		return st.handleDone()
	}

	// Parse JSON
	var chunk streamChunk
	if err := json.Unmarshal([]byte(data), &chunk); err != nil {
		return err
	}

	// Handle usage-only chunks (empty choices, final usage report)
	if len(chunk.Choices) == 0 {
		if chunk.Usage != nil {
			st.inputTokens = chunk.Usage.PromptTokens
			st.outputTokens = chunk.Usage.CompletionTokens
		}
		return nil
	}

	delta := chunk.Choices[0].Delta
	finishReason := chunk.Choices[0].FinishReason

	// Extract input tokens from first chunk if available
	if !st.started && chunk.Usage != nil {
		st.inputTokens = chunk.Usage.PromptTokens
	}

	// First chunk - send ping then message_start
	if !st.started {
		if err := st.sendPing(); err != nil {
			return err
		}
		if err := st.sendMessageStart(); err != nil {
			return err
		}
		st.started = true
	}

	// Handle reasoning/thinking content
	if delta.ReasoningContent != "" {
		if err := st.handleThinkingContent(delta.ReasoningContent); err != nil {
			return err
		}
	}

	// Handle content (text)
	if delta.Content != "" {
		if err := st.handleTextContent(delta.Content); err != nil {
			return err
		}
	}

	// Handle tool calls
	if len(delta.ToolCalls) > 0 {
		if err := st.handleToolCalls(delta.ToolCalls); err != nil {
			return err
		}
	}

	// Handle finish reason
	if finishReason != "" && finishReason != "null" {
		return st.handleFinish(finishReason, chunk.Usage)
	}

	return nil
}

// handleDone handles the [DONE] signal.
func (st *StreamTranslator) handleDone() error {
	// If finish was already handled via finish_reason, just return
	if st.finished {
		return nil
	}
	// Close any open block
	if st.blockOpen {
		if err := st.sendContentBlockStop(); err != nil {
			return err
		}
	}
	// Send message_delta with end_turn stop reason
	if err := st.sendMessageDelta(finishReasonEndTurn, st.outputTokens); err != nil {
		return err
	}
	// Send message_stop
	return st.sendMessageStop()
}

// handleTextContent handles incoming text content.
func (st *StreamTranslator) handleTextContent(content string) error {
	// If no block is open or current block is not text, open a new text block
	if !st.blockOpen || st.blockType != "text" {
		// Close previous block if open (thinking or tool_use)
		if st.blockOpen {
			if err := st.sendContentBlockStop(); err != nil {
				return err
			}
		}
		// Open new text block
		if err := st.sendContentBlockStart("text"); err != nil {
			return err
		}
	}

	// Send content_block_delta with text
	return st.sendContentBlockDeltaText(content)
}

// handleThinkingContent handles incoming reasoning/thinking content.
func (st *StreamTranslator) handleThinkingContent(content string) error {
	// If no thinking block is open, open one
	if !st.blockOpen || st.blockType != "thinking" {
		// Close previous block if open
		if st.blockOpen {
			if err := st.sendContentBlockStop(); err != nil {
				return err
			}
		}
		// Open new thinking block
		if err := st.sendContentBlockStart("thinking"); err != nil {
			return err
		}
	}

	// Send content_block_delta with thinking text
	return st.sendContentBlockDeltaThinking(content)
}

// handleToolCalls handles incoming tool calls.
func (st *StreamTranslator) handleToolCalls(toolCalls []streamToolCall) error {
	// Close any non-tool_use block if open (text or thinking)
	if st.blockOpen && st.blockType != "tool_use" {
		if err := st.sendContentBlockStop(); err != nil {
			return err
		}
	}

	for _, tc := range toolCalls {
		// If tool has an ID, this is the first chunk - open the block
		if tc.ID != "" {
			// Close previous tool block if open
			if st.blockOpen && st.blockType == "tool_use" {
				if err := st.sendContentBlockStop(); err != nil {
					return err
				}
			}
			// Open new tool_use block
			if err := st.sendContentBlockStartToolUse(tc.ID, tc.Function.Name); err != nil {
				return err
			}
		}

		// Send the arguments delta
		if tc.Function.Arguments != "" {
			if err := st.sendContentBlockDeltaToolUse(tc.Function.Arguments); err != nil {
				return err
			}
		}
	}

	return nil
}

// handleFinish handles the finish reason.
func (st *StreamTranslator) handleFinish(reason string, usage *struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
},
) error {
	// Close any open block
	if st.blockOpen {
		if err := st.sendContentBlockStop(); err != nil {
			return err
		}
	}

	// Map finish reason to Anthropic stop reason
	stopReason := mapFinishReason(reason)

	outputTokens := st.outputTokens
	if usage != nil {
		outputTokens = usage.CompletionTokens
	}

	// Send message_delta
	if err := st.sendMessageDelta(stopReason, outputTokens); err != nil {
		return err
	}

	st.finished = true

	// Send message_stop
	return st.sendMessageStop()
}

// mapFinishReason maps OpenAI finish_reason to Anthropic stop_reason.
func mapFinishReason(reason string) string {
	switch reason {
	case finishReasonStop:
		return finishReasonEndTurn
	case finishReasonToolCalls:
		return "tool_use"
	case finishReasonLength:
		return finishReasonMaxTokens
	default:
		return reason
	}
}

// sendMessageStart sends the message_start event.
func (st *StreamTranslator) sendMessageStart() error {
	event := messageStartEvent{
		Type: "message_start",
		Message: MessagesResponse{
			ID:      st.msgID,
			Type:    "message",
			Role:    "assistant",
			Model:   st.model,
			Content: []ContentBlock{},
			Usage: Usage{
				InputTokens: st.inputTokens,
			},
		},
	}
	return st.writeEvent("message_start", event)
}

// sendContentBlockStart sends a content_block_start event for text.
func (st *StreamTranslator) sendContentBlockStart(blockType string) error {
	event := contentBlockStartEvent{
		Type:  "content_block_start",
		Index: st.blockIndex,
		ContentBlock: ContentBlock{
			Type: blockType,
		},
	}
	st.blockOpen = true
	st.blockType = blockType
	return st.writeEvent("content_block_start", event)
}

// sendContentBlockStartToolUse sends a content_block_start event for tool_use.
func (st *StreamTranslator) sendContentBlockStartToolUse(id, name string) error {
	event := contentBlockStartEvent{
		Type:  "content_block_start",
		Index: st.blockIndex,
		ContentBlock: ContentBlock{
			Type: "tool_use",
			ID:   id,
			Name: name,
		},
	}
	st.blockOpen = true
	st.blockType = "tool_use"
	return st.writeEvent("content_block_start", event)
}

// sendContentBlockDeltaText sends a content_block_delta event with text.
func (st *StreamTranslator) sendContentBlockDeltaText(text string) error {
	delta := json.RawMessage(fmt.Sprintf(`{"type":"text_delta","text":%s}`, jsonString(text)))
	event := contentBlockDeltaEvent{
		Type:  "content_block_delta",
		Index: st.blockIndex,
		Delta: delta,
	}
	return st.writeEvent("content_block_delta", event)
}

// sendContentBlockDeltaToolUse sends a content_block_delta event for tool_use.
func (st *StreamTranslator) sendContentBlockDeltaToolUse(partialJson string) error {
	delta := json.RawMessage(fmt.Sprintf(`{"type":"input_json_delta","partial_json":%s}`, jsonString(partialJson)))
	event := contentBlockDeltaEvent{
		Type:  "content_block_delta",
		Index: st.blockIndex,
		Delta: delta,
	}
	return st.writeEvent("content_block_delta", event)
}

// sendContentBlockDeltaThinking sends a content_block_delta event for thinking.
func (st *StreamTranslator) sendContentBlockDeltaThinking(thinking string) error {
	delta := json.RawMessage(fmt.Sprintf(`{"type":"thinking_delta","thinking":%s}`, jsonString(thinking)))
	event := contentBlockDeltaEvent{
		Type:  "content_block_delta",
		Index: st.blockIndex,
		Delta: delta,
	}
	return st.writeEvent("content_block_delta", event)
}

// sendContentBlockDeltaSignature sends a content_block_delta event with signature_delta.
func (st *StreamTranslator) sendContentBlockDeltaSignature(signature string) error {
	delta := json.RawMessage(fmt.Sprintf(`{"type":"signature_delta","signature":%s}`, jsonString(signature)))
	event := contentBlockDeltaEvent{
		Type:  "content_block_delta",
		Index: st.blockIndex,
		Delta: delta,
	}
	return st.writeEvent("content_block_delta", event)
}

// sendPing sends a ping event to keep the connection alive.
func (st *StreamTranslator) sendPing() error {
	return st.writeEvent("ping", struct {
		Type string `json:"type"`
	}{Type: "ping"})
}

// sendContentBlockStop sends a content_block_stop event.
func (st *StreamTranslator) sendContentBlockStop() error {
	// Send placeholder signature for thinking blocks (required by Anthropic API)
	if st.blockType == "thinking" {
		if err := st.sendContentBlockDeltaSignature("placeholder-signature"); err != nil {
			return err
		}
	}
	event := contentBlockStopEvent{
		Type:  "content_block_stop",
		Index: st.blockIndex,
	}
	st.blockOpen = false
	st.blockIndex++
	return st.writeEvent("content_block_stop", event)
}

// sendMessageDelta sends the message_delta event.
func (st *StreamTranslator) sendMessageDelta(stopReason string, outputTokens int) error {
	event := messageDeltaEvent{
		Type: "message_delta",
		Delta: messageDelta{
			StopReason: stopReason,
		},
		Usage: &deltaUsage{
			OutputTokens: outputTokens,
		},
	}
	return st.writeEvent("message_delta", event)
}

// sendMessageStop sends the message_stop event.
func (st *StreamTranslator) sendMessageStop() error {
	event := messageStopEvent{
		Type: "message_stop",
	}
	return st.writeEvent("message_stop", event)
}

// writeEvent writes an SSE event to the underlying writer.
func (st *StreamTranslator) writeEvent(eventType string, data interface{}) error {
	jsonData, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(st.w, "event: %s\ndata: %s\n\n", eventType, jsonData)
	if f, ok := st.w.(http.Flusher); ok {
		f.Flush()
	}
	return err
}

// jsonString properly escapes a string for JSON.
func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// Event data structures for Anthropic streaming

type messageStartEvent struct {
	Type    string           `json:"type"` // "message_start"
	Message MessagesResponse `json:"message"`
}

type contentBlockStartEvent struct {
	Type         string       `json:"type"` // "content_block_start"
	Index        int          `json:"index"`
	ContentBlock ContentBlock `json:"content_block"`
}

type contentBlockDeltaEvent struct {
	Type  string          `json:"type"` // "content_block_delta"
	Index int             `json:"index"`
	Delta json.RawMessage `json:"delta"`
}

type contentBlockStopEvent struct {
	Type  string `json:"type"` // "content_block_stop"
	Index int    `json:"index"`
}

type messageDeltaEvent struct {
	Type  string       `json:"type"` // "message_delta"
	Delta messageDelta `json:"delta"`
	Usage *deltaUsage  `json:"usage"`
}

type messageDelta struct {
	StopReason string `json:"stop_reason"`
}

type deltaUsage struct {
	OutputTokens int `json:"output_tokens"`
}

type messageStopEvent struct {
	Type string `json:"type"` // "message_stop"
}
