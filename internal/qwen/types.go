// Package qwen defines all OpenAI-compatible request/response types used by
// the Qwen proxy, including Qwen-specific extension fields.
package qwen

import "encoding/json"

// ─── Chat completion request ──────────────────────────────────────────────────

// ChatCompletionRequest mirrors the OpenAI /v1/chat/completions payload with
// additional Qwen-specific extension fields.
type ChatCompletionRequest struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`

	Temperature          *float64 `json:"temperature,omitempty"`
	MaxTokens            *int     `json:"max_tokens,omitempty"`
	TopP                 *float64 `json:"top_p,omitempty"`
	TopK                 *int     `json:"top_k,omitempty"`              // Qwen-specific
	RepetitionPenalty    *float64 `json:"repetition_penalty,omitempty"` // Qwen-specific
	Stop                 []string `json:"stop,omitempty"`
	EnableThinking       *bool    `json:"enable_thinking,omitempty"`        // Qwen-specific
	ThinkingBudgetTokens *int     `json:"thinking_budget_tokens,omitempty"` // Qwen-specific

	Tools      []Tool          `json:"tools,omitempty"`
	ToolChoice json.RawMessage `json:"tool_choice,omitempty"` // "auto"|"none"|object

	Stream        *bool          `json:"stream,omitempty"`
	StreamOptions *StreamOptions `json:"stream_options,omitempty"`
}

// Message represents one turn in the conversation.
// Content is json.RawMessage to support both string and multi-part []ContentPart.
type Message struct {
	Role             string          `json:"role"`
	Content          json.RawMessage `json:"content,omitempty"`
	ReasoningContent string          `json:"reasoning_content,omitempty"`
	ToolCalls        []ToolCall      `json:"tool_calls,omitempty"`
	ToolCallID       string          `json:"tool_call_id,omitempty"`
	Name             string          `json:"name,omitempty"`
}

// ContentPart is one element of a multi-modal message array.
type ContentPart struct {
	Type     string    `json:"type"`
	Text     string    `json:"text,omitempty"`
	ImageURL *ImageURL `json:"image_url,omitempty"`
}

// ImageURL holds the URL for an image content part.
type ImageURL struct {
	URL    string `json:"url"`
	Detail string `json:"detail,omitempty"`
}

// Tool describes a callable function exposed to the model.
type Tool struct {
	Type     string             `json:"type"`
	Function FunctionDefinition `json:"function"`
}

// FunctionDefinition describes a function's schema.
type FunctionDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

// ToolCall is a function invocation produced by the model.
type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function FunctionCall `json:"function"`
}

// FunctionCall holds the name and serialised arguments for a tool call.
type FunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// StreamOptions controls metadata emission in stream mode.
type StreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

// ─── Chat completion response ─────────────────────────────────────────────────

// ChatCompletionResponse is the OpenAI-compatible response body.
type ChatCompletionResponse struct {
	ID      string   `json:"id"`
	Object  string   `json:"object"`
	Created int64    `json:"created"`
	Model   string   `json:"model"`
	Choices []Choice `json:"choices"`
	Usage   *Usage   `json:"usage,omitempty"`
}

// Choice is one generated completion alternative.
type Choice struct {
	Index        int         `json:"index"`
	Message      *Message    `json:"message,omitempty"`
	Delta        *Delta      `json:"delta,omitempty"`
	FinishReason string      `json:"finish_reason"`
	Logprobs     interface{} `json:"logprobs,omitempty"`
}

// Delta carries incremental content in streaming mode.
type Delta struct {
	Role      string     `json:"role,omitempty"`
	Content   string     `json:"content,omitempty"`
	ToolCalls []ToolCall `json:"tool_calls,omitempty"`
}

// Usage reports token consumption.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// ─── Models list ──────────────────────────────────────────────────────────────

// ModelListResponse is the OpenAI-compatible GET /v1/models payload.
type ModelListResponse struct {
	Object string      `json:"object"`
	Data   []ModelInfo `json:"data"`
}

// ModelInfo describes one available model.
type ModelInfo struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	OwnedBy string `json:"owned_by"`
}

// ─── Web search ───────────────────────────────────────────────────────────────

// WebSearchRequest is the Qwen-specific web-search payload.
type WebSearchRequest struct {
	Query string `json:"uq"`
	Page  int    `json:"page"`
	Rows  int    `json:"rows"`
}
