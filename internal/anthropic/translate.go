package anthropic

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/polystree/qwen-code-oai-proxy/internal/qwen"
)

// boolPtr returns a pointer to a bool value.
func boolPtr(b bool) *bool {
	return &b
}

// TranslateRequest converts an Anthropic Messages API request to OpenAI-compatible format.
//
//nolint:gocognit // High complexity is inherent to translating between two rich API formats.
func TranslateRequest(req *MessagesRequest) (*qwen.ChatCompletionRequest, error) {
	if req == nil {
		return nil, fmt.Errorf("nil request")
	}

	// Start building the OpenAI request
	openaiReq := &qwen.ChatCompletionRequest{
		Model: req.Model,
	}

	// Handle MaxTokens
	if req.MaxTokens > 0 {
		openaiReq.MaxTokens = &req.MaxTokens
	}

	// Handle Temperature
	openaiReq.Temperature = req.Temperature

	// Handle TopP
	openaiReq.TopP = req.TopP

	// Handle TopK
	openaiReq.TopK = req.TopK

	// Handle Stream
	openaiReq.Stream = req.Stream

	// Handle StreamOptions - if streaming, include usage
	if req.Stream != nil && *req.Stream {
		openaiReq.StreamOptions = &qwen.StreamOptions{IncludeUsage: true}
	}

	// Handle Thinking config - enable thinking if specified
	if req.Thinking != nil && req.Thinking.Type == "enabled" {
		openaiReq.EnableThinking = boolPtr(true)
		if req.Thinking.BudgetTokens > 0 {
			bt := req.Thinking.BudgetTokens
			openaiReq.ThinkingBudgetTokens = &bt
		}
	}

	// Handle System message - prepend to messages
	messages := make([]qwen.Message, 0)

	// Parse system message
	if req.System != nil {
		var systemContent string

		// Try to parse as []SystemBlock first
		var systemBlocks []SystemBlock
		if err := json.Unmarshal(req.System, &systemBlocks); err == nil {
			// It's an array of SystemBlock
			for _, block := range systemBlocks {
				systemContent += block.Text
			}
		} else {
			// It's a string
			systemContent = string(req.System)
		}

		if systemContent != "" {
			messages = append(messages, qwen.Message{
				Role:    "system",
				Content: json.RawMessage(escapeJSONString(systemContent)),
			})
		}
	}

	// Convert Anthropic messages to OpenAI format
	for _, msg := range req.Messages {
		qwenMsgs, err := convertMessage(msg)
		if err != nil {
			return nil, fmt.Errorf("failed to convert message: %w", err)
		}
		messages = append(messages, qwenMsgs...)
	}
	openaiReq.Messages = messages

	// Convert Tools
	if len(req.Tools) > 0 {
		openaiReq.Tools = make([]qwen.Tool, len(req.Tools))
		for i, tool := range req.Tools {
			openaiReq.Tools[i] = qwen.Tool{
				Type: "function",
				Function: qwen.FunctionDefinition{
					Name:        tool.Name,
					Description: tool.Description,
					Parameters:  tool.InputSchema,
				},
			}
		}
	}

	// Convert ToolChoice
	if req.ToolChoice != nil {
		toolChoiceJSON, err := convertToolChoice(req.ToolChoice)
		if err != nil {
			return nil, fmt.Errorf("failed to convert tool_choice: %w", err)
		}
		openaiReq.ToolChoice = toolChoiceJSON
	}

	// Handle StopSequences
	if len(req.StopSequences) > 0 {
		openaiReq.Stop = req.StopSequences
	}

	return openaiReq, nil
}

// convertMessage converts a single Anthropic message to OpenAI format.
//
//nolint:gocognit,gocyclo // High complexity is inherent to multi-content-type message conversion.
func convertMessage(msg Message) ([]qwen.Message, error) {
	if msg.Content == nil {
		return []qwen.Message{{Role: msg.Role}}, nil
	}

	// Try to parse as []ContentBlock first
	var blocks []ContentBlock
	if err := json.Unmarshal(msg.Content, &blocks); err != nil {
		// It's a string - use as-is
		return []qwen.Message{{Role: msg.Role, Content: msg.Content}}, nil
	}

	// It's an array of ContentBlock - process each type
	var result []qwen.Message
	parts := make([]qwen.ContentPart, 0)
	toolCalls := make([]qwen.ToolCall, 0)

	for i := range blocks {
		block := blocks[i]
		switch block.Type {
		case "text":
			parts = append(parts, qwen.ContentPart{
				Type: "text",
				Text: block.Text,
			})
		case "image":
			if block.Source != nil {
				imageURL := fmt.Sprintf("data:%s;base64,%s", block.Source.MediaType, block.Source.Data)
				parts = append(parts, qwen.ContentPart{
					Type: "image_url",
					ImageURL: &qwen.ImageURL{
						URL: imageURL,
					},
				})
			}
		case "tool_use":
			toolCall := qwen.ToolCall{
				ID:   block.ID,
				Type: "function",
				Function: qwen.FunctionCall{
					Name:      block.Name,
					Arguments: string(block.Input),
				},
			}
			toolCalls = append(toolCalls, toolCall)
		case "tool_result":
			// tool_result becomes a separate message with role "tool"
			var toolContent string
			if block.Content != nil {
				// Content can be a string or an array of content blocks
				var innerBlocks []ContentBlock
				if err := json.Unmarshal(block.Content, &innerBlocks); err == nil {
					// Array of content blocks - extract text
					for j := range innerBlocks {
						inner := innerBlocks[j]
						if inner.Type == "text" {
							toolContent += inner.Text
						}
					}
				} else {
					// Try as string
					var s string
					if err := json.Unmarshal(block.Content, &s); err == nil {
						toolContent = s
					} else {
						toolContent = string(block.Content)
					}
				}
			}
			result = append(result, qwen.Message{
				Role:       "tool",
				Content:    json.RawMessage(escapeJSONString(toolContent)),
				ToolCallID: block.ToolUseID,
			})
		case "thinking":
			// Skip thinking blocks - handled via enable_thinking flag
			continue
		}
	}

	// Build the primary message (if there are any parts or tool calls)
	if len(parts) > 0 || len(toolCalls) > 0 {
		qwenMsg := qwen.Message{Role: msg.Role}
		if len(parts) > 0 {
			partsJSON, err := json.Marshal(parts)
			if err != nil {
				return nil, fmt.Errorf("failed to marshal content parts: %w", err)
			}
			qwenMsg.Content = partsJSON
		}
		if len(toolCalls) > 0 {
			qwenMsg.ToolCalls = toolCalls
		}
		// Primary message goes first, then tool result messages
		result = append([]qwen.Message{qwenMsg}, result...)
	}

	if len(result) == 0 {
		return []qwen.Message{{Role: msg.Role}}, nil
	}

	return result, nil
}

// convertToolChoice converts Anthropic ToolChoice to OpenAI format.
func convertToolChoice(tc *ToolChoice) (json.RawMessage, error) {
	if tc == nil {
		return nil, nil
	}

	switch tc.Type {
	case "auto":
		return json.RawMessage(`"auto"`), nil
	case "any":
		return json.RawMessage(`"required"`), nil
	case "tool":
		if tc.Name != "" {
			toolChoiceObj := map[string]interface{}{
				"type": "function",
				"function": map[string]string{
					"name": tc.Name,
				},
			}
			return json.Marshal(toolChoiceObj)
		}
		return json.RawMessage(`"auto"`), nil
	default:
		return json.RawMessage(`"auto"`), nil
	}
}

// escapeJSONString escapes special characters in a JSON string.
func escapeJSONString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// TranslateResponse converts an OpenAI-compatible response to Anthropic Messages API format.
func TranslateResponse(resp *qwen.ChatCompletionResponse) *MessagesResponse {
	if resp == nil {
		return nil
	}

	// Get the first choice
	var content []ContentBlock
	stopReason := finishReasonEndTurn

	if len(resp.Choices) > 0 {
		choice := resp.Choices[0]
		msg := choice.Message

		// Convert FinishReason to Anthropic StopReason
		switch choice.FinishReason {
		case finishReasonStop:
			stopReason = finishReasonEndTurn
		case finishReasonLength:
			stopReason = finishReasonMaxTokens
		case finishReasonToolCalls:
			stopReason = "tool_use"
		default:
			stopReason = finishReasonEndTurn
		}

		// Convert message content
		if msg != nil {
			content = convertResponseContent(msg)
		}
	}

	// Handle case where ID is empty
	id := resp.ID
	if id == "" {
		id = "msg_" + GenerateID()
	}

	// Map usage
	usage := Usage{
		InputTokens:  0,
		OutputTokens: 0,
	}
	if resp.Usage != nil {
		usage.InputTokens = resp.Usage.PromptTokens
		usage.OutputTokens = resp.Usage.CompletionTokens
	}

	return &MessagesResponse{
		ID:         id,
		Type:       "message",
		Role:       "assistant",
		Content:    content,
		Model:      resp.Model,
		StopReason: &stopReason,
		Usage:      usage,
	}
}

// convertResponseContent converts an OpenAI message to Anthropic ContentBlocks.
//
//nolint:gocognit // High complexity is inherent to mapping multi-type OpenAI content to Anthropic blocks.
func convertResponseContent(msg *qwen.Message) []ContentBlock {
	blocks := make([]ContentBlock, 0)

	// Handle reasoning/thinking content
	if msg.ReasoningContent != "" {
		blocks = append(blocks, ContentBlock{
			Type:      "thinking",
			Thinking:  msg.ReasoningContent,
			Signature: "placeholder-signature",
		})
	}

	// Handle text content
	if msg.Content != nil {
		// Try to parse as string first
		var textStr string
		if err := json.Unmarshal(msg.Content, &textStr); err == nil {
			// It's a JSON string
			if textStr != "" {
				blocks = append(blocks, ContentBlock{
					Type: "text",
					Text: textStr,
				})
			}
		} else {
			// Try as array of ContentParts
			var parts []qwen.ContentPart
			if err := json.Unmarshal(msg.Content, &parts); err == nil {
				for _, part := range parts {
					if part.Type == "text" {
						blocks = append(blocks, ContentBlock{
							Type: "text",
							Text: part.Text,
						})
					} else if part.Type == "image_url" && part.ImageURL != nil {
						url := part.ImageURL.URL
						if strings.HasPrefix(url, "data:image/") {
							commaIdx := strings.IndexByte(url, ',')
							if commaIdx != -1 {
								semiIdx := strings.IndexByte(url, ';')
								mediaType := "image/jpeg" // default
								if semiIdx > 5 && semiIdx < commaIdx {
									mediaType = url[5:semiIdx]
								}
								blocks = append(blocks, ContentBlock{
									Type: "image",
									Source: &ImageSource{
										Type:      "base64",
										MediaType: mediaType,
										Data:      url[commaIdx+1:],
									},
								})
							}
						}
					}
				}
			}
		}
	}

	// Handle tool calls
	if len(msg.ToolCalls) > 0 {
		for _, tc := range msg.ToolCalls {
			// Parse arguments JSON
			var input json.RawMessage
			if err := json.Unmarshal([]byte(tc.Function.Arguments), &input); err != nil {
				input = json.RawMessage(tc.Function.Arguments)
			}

			blocks = append(blocks, ContentBlock{
				Type:  "tool_use",
				ID:    tc.ID,
				Name:  tc.Function.Name,
				Input: input,
			})
		}
	}

	return blocks
}

// GenerateID generates a UUID-like random hex string.
func GenerateID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
