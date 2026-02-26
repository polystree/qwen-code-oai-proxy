// Package anthropic defines Anthropic Messages API request/response types.
package anthropic

import "encoding/json"

// MessagesRequest represents an Anthropic Messages API request.
type MessagesRequest struct {
	Model         string          `json:"model"`
	Messages      []Message       `json:"messages"`
	MaxTokens     int             `json:"max_tokens"`
	System        json.RawMessage `json:"system,omitempty"` // string or []SystemBlock
	Stream        *bool           `json:"stream,omitempty"`
	Temperature   *float64        `json:"temperature,omitempty"`
	TopP          *float64        `json:"top_p,omitempty"`
	TopK          *int            `json:"top_k,omitempty"`
	StopSequences []string        `json:"stop_sequences,omitempty"`
	Metadata      *Metadata       `json:"metadata,omitempty"`
	Tools         []Tool          `json:"tools,omitempty"`
	ToolChoice    *ToolChoice     `json:"tool_choice,omitempty"`
	Thinking      *ThinkingConfig `json:"thinking,omitempty"`
}

type Message struct {
	Role    string          `json:"role"`    // "user" or "assistant"
	Content json.RawMessage `json:"content"` // string or []ContentBlock
}

type SystemBlock struct {
	Type         string        `json:"type"` // "text"
	Text         string        `json:"text"`
	CacheControl *CacheControl `json:"cache_control,omitempty"`
}

type CacheControl struct {
	Type string `json:"type"` // "ephemeral"
}

// ContentBlock - used in both request and response.
type ContentBlock struct {
	Type         string          `json:"type"` // "text", "image", "tool_use", "tool_result", "thinking", "redacted_thinking"
	Text         string          `json:"text,omitempty"`
	ID           string          `json:"id,omitempty"`            // for tool_use
	Name         string          `json:"name,omitempty"`          // for tool_use
	Input        json.RawMessage `json:"input,omitempty"`         // for tool_use
	Content      json.RawMessage `json:"content,omitempty"`       // for tool_result (string or []ContentBlock)
	ToolUseID    string          `json:"tool_use_id,omitempty"`   // for tool_result
	IsError      *bool           `json:"is_error,omitempty"`      // for tool_result
	Thinking     string          `json:"thinking,omitempty"`      // for thinking blocks
	Signature    string          `json:"signature,omitempty"`     // for thinking blocks
	CacheControl *CacheControl   `json:"cache_control,omitempty"` // for prompt caching
	Data         string          `json:"data,omitempty"`          // for redacted_thinking
	Source       *ImageSource    `json:"source,omitempty"`        // for image blocks
}

type ImageSource struct {
	Type      string `json:"type"` // "base64"
	MediaType string `json:"media_type"`
	Data      string `json:"data"`
}

type Metadata struct {
	UserID string `json:"user_id,omitempty"`
}

type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema"`
}

type ToolChoice struct {
	Type                   string `json:"type"`           // "auto", "any", "tool"
	Name                   string `json:"name,omitempty"` // when type is "tool"
	DisableParallelToolUse *bool  `json:"disable_parallel_tool_use,omitempty"`
}

type ThinkingConfig struct {
	Type         string `json:"type"` // "enabled" or "disabled"
	BudgetTokens int    `json:"budget_tokens,omitempty"`
}

// MessagesResponse represents an Anthropic Messages API response.
type MessagesResponse struct {
	ID           string         `json:"id"`
	Type         string         `json:"type"` // always "message"
	Role         string         `json:"role"` // always "assistant"
	Content      []ContentBlock `json:"content"`
	Model        string         `json:"model"`
	StopReason   *string        `json:"stop_reason"` // "end_turn", "max_tokens", "stop_sequence", "tool_use"
	StopSequence *string        `json:"stop_sequence"`
	Usage        Usage          `json:"usage"`
}

type Usage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens,omitempty"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens,omitempty"`
}
